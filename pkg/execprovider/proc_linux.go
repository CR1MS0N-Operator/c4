//go:build linux

package execprovider

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

func groupProbeExists(err error) bool {
	return err == nil || errors.Is(err, os.ErrPermission)
}

// groupExists reports whether the process group still has a live member.
// Signal zero alone remains true for a group containing only unreaped zombies;
// treating that as live would strand the teardown record forever because a
// zombie has no environment left to verify. If /proc cannot be inspected
// completely (for example under hidepid), fall back to presence: refusing
// teardown is safer than mistaking an inaccessible live group for a dead one.
func groupExists(pgid int) bool {
	probeErr := syscall.Kill(-pgid, 0)
	if !groupProbeExists(probeErr) {
		return false
	}
	live, err := groupHasLiveMembers(pgid)
	if err != nil {
		return true
	}
	return live
}

func groupHasLiveMembers(pgid int) (bool, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, fmt.Errorf("scan /proc: %w", err)
	}
	sawMember := false
	incomplete := false
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		stat, err := readProcStat("/proc", pid)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			incomplete = true
			continue
		}
		if stat.pgid != pgid {
			continue
		}
		sawMember = true
		if processStatLive(stat) {
			return true, nil
		}
	}
	if incomplete {
		return false, errors.New("some /proc process states were unreadable")
	}
	if !sawMember {
		// A successful signal-zero probe followed by an empty scan means the
		// group either exited in the race between the two or procfs hid every
		// member. Empty alone cannot prove the first case, so stay fail-closed.
		return false, errors.New("no process group members visible in /proc")
	}
	return false, nil
}

type processStat struct {
	state   byte
	pgid    int
	threads int
}

// processStatLive reports whether a task still represents live execution.
// Linux keeps a zombie thread-group leader visible while its other threads
// continue running; num_threads includes that leader, so a single-threaded
// fully dead zombie has count 1 while a leader with surviving workers has a
// larger count.
func processStatLive(stat processStat) bool {
	switch stat.state {
	case 'Z':
		return stat.threads > 1
	case 'X', 'x':
		return false
	default:
		return true
	}
}

// readProcStat reads state, process group id, and thread count from
// /<proc>/<pid>/stat. The comm field may contain spaces and parentheses, so
// fields are parsed after the final ')'.
func readProcStat(procRoot string, pid int) (processStat, error) {
	stat, err := os.ReadFile(fmt.Sprintf("%s/%d/stat", procRoot, pid))
	if err != nil {
		return processStat{}, err
	}
	s := string(stat)
	idx := strings.LastIndex(s, ")")
	if idx < 0 || idx+2 >= len(s) {
		return processStat{}, fmt.Errorf("malformed %s/%d/stat", procRoot, pid)
	}
	fields := strings.Fields(s[idx+1:])
	// fields[0] is state (field 3); pgrp is field 5, i.e. index 2 here;
	// num_threads is field 20, i.e. index 17 here.
	if len(fields) < 18 || len(fields[0]) != 1 {
		return processStat{}, fmt.Errorf("malformed %s/%d/stat", procRoot, pid)
	}
	pgid, err := strconv.Atoi(fields[2])
	if err != nil {
		return processStat{}, fmt.Errorf("malformed process group in %s/%d/stat", procRoot, pid)
	}
	threads, err := strconv.Atoi(fields[17])
	if err != nil {
		return processStat{}, fmt.Errorf("malformed thread count in %s/%d/stat", procRoot, pid)
	}
	return processStat{state: fields[0][0], pgid: pgid, threads: threads}, nil
}

// groupTokenMatch reports whether at least one live process in process group
// pgid carries the deploy-time token in its environment. The token is random
// per deploy and inherited by children of the start command, so a process
// group that was recycled after the original one exited cannot reproduce it.
func groupTokenMatch(pgid int, token string) (bool, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, fmt.Errorf("scan /proc: %w", err)
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if procPgid(pid) != pgid {
			continue
		}
		if processEnvHasToken(pid, token) {
			return true, nil
		}
	}
	return false, nil
}

// processEnvHasToken checks the process environment. A zombie thread-group
// leader can have no readable environment while surviving threads still do,
// so fall back to the task entries before concluding the token is absent.
func processEnvHasToken(pid int, token string) bool {
	if environHasToken(fmt.Sprintf("/proc/%d/environ", pid), token) {
		return true
	}
	tasks, err := os.ReadDir(fmt.Sprintf("/proc/%d/task", pid))
	if err != nil {
		return false
	}
	for _, task := range tasks {
		if _, err := strconv.Atoi(task.Name()); err != nil {
			continue
		}
		if environHasToken(fmt.Sprintf("/proc/%d/task/%s/environ", pid, task.Name()), token) {
			return true
		}
	}
	return false
}

func environHasToken(path, token string) bool {
	env, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, entry := range strings.Split(string(env), "\x00") {
		if entry == tokenEnvVar+"="+token {
			return true
		}
	}
	return false
}

func procStateAndPgid(pid int) (byte, int, error) {
	stat, err := readProcStat("/proc", pid)
	if err != nil {
		return 0, -1, err
	}
	return stat.state, stat.pgid, nil
}

// procPgid reads the process group id of pid from /proc/<pid>/stat.
// Returns -1 when unreadable. The comm field may contain spaces and
// parentheses, so fields are parsed after the final ')'.
func procPgid(pid int) int {
	stat, err := readProcStat("/proc", pid)
	if err != nil {
		return -1
	}
	return stat.pgid
}
