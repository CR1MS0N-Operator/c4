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
	incomplete := false
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		state, memberPgid, err := procStateAndPgid(pid)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			incomplete = true
			continue
		}
		if memberPgid != pgid {
			continue
		}
		if state != 'Z' && state != 'X' && state != 'x' {
			return true, nil
		}
	}
	if incomplete {
		return false, errors.New("some /proc process states were unreadable")
	}
	return false, nil
}

// procStateAndPgid reads state and process group id from /proc/<pid>/stat.
// The comm field may contain spaces and parentheses, so fields are parsed
// after the final ')'.
func procStateAndPgid(pid int) (byte, int, error) {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, -1, err
	}
	s := string(stat)
	idx := strings.LastIndex(s, ")")
	if idx < 0 || idx+2 >= len(s) {
		return 0, -1, fmt.Errorf("malformed /proc/%d/stat", pid)
	}
	fields := strings.Fields(s[idx+1:])
	// fields[0] is state (field 3); pgrp is field 5, i.e. index 2 here.
	if len(fields) < 3 || len(fields[0]) != 1 {
		return 0, -1, fmt.Errorf("malformed /proc/%d/stat", pid)
	}
	pgid, err := strconv.Atoi(fields[2])
	if err != nil {
		return 0, -1, fmt.Errorf("malformed process group in /proc/%d/stat", pid)
	}
	return fields[0][0], pgid, nil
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
		env, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
		if err != nil {
			continue
		}
		for _, entry := range strings.Split(string(env), "\x00") {
			if entry == tokenEnvVar+"="+token {
				return true, nil
			}
		}
	}
	return false, nil
}

// procPgid reads the process group id of pid from /proc/<pid>/stat.
// Returns -1 when unreadable. The comm field may contain spaces and
// parentheses, so fields are parsed after the final ')'.
func procPgid(pid int) int {
	_, pgid, err := procStateAndPgid(pid)
	if err != nil {
		return -1
	}
	return pgid
}
