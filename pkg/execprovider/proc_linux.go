//go:build linux

package execprovider

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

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
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return -1
	}
	s := string(stat)
	idx := strings.LastIndex(s, ")")
	if idx < 0 || idx+2 >= len(s) {
		return -1
	}
	fields := strings.Fields(s[idx+1:])
	// fields[0] is state (field 3); pgrp is field 5, i.e. index 2 here.
	if len(fields) < 3 {
		return -1
	}
	pgid, err := strconv.Atoi(fields[2])
	if err != nil {
		return -1
	}
	return pgid
}
