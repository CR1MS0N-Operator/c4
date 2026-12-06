//go:build linux

package sliver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// rootInUse inspects live process environments before deleting a Sliver root.
// A c4-managed daemon always carries SLIVER_ROOT_DIR; a sliver-server process
// without it can only use the framework's ~/.sliver default, which is checked
// after resolving that home symlink and conservatively by basename as well.
func rootInUse(root string) (bool, error) {
	defaultHome := ""
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if resolved, err := resolveFilesystemPath(filepath.Join(home, ".sliver")); err == nil {
			defaultHome = resolved
		}
	}
	defaultHomeOverlaps := defaultHome != "" && (samePathOrDescendant(defaultHome, root) || samePathOrDescendant(root, defaultHome))

	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		env, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "environ"))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			// Linux can hide another account's environment while still exposing
			// enough process metadata to identify a daemon. Treat that as
			// indeterminate rather than clearance to delete a shared root.
			if processIsSliverServer(entry.Name()) {
				return false, fmt.Errorf("cannot inspect environment of live sliver-server process %s", entry.Name())
			}
			continue
		}
		rootSet := false
		for _, item := range strings.Split(string(env), "\x00") {
			value, found := strings.CutPrefix(item, "SLIVER_ROOT_DIR=")
			if !found {
				continue
			}
			rootSet = true
			if value != "" && samePathOrDescendant(value, root) {
				return true, nil
			}
		}
		if !rootSet && (defaultHomeOverlaps || filepath.Base(root) == ".sliver") && processIsSliverServer(entry.Name()) {
			return true, nil
		}
	}
	return false, nil
}

func processIsSliverServer(pid string) bool {
	comm, err := os.ReadFile(filepath.Join("/proc", pid, "comm"))
	if err == nil && strings.TrimSpace(string(comm)) == "sliver-server" {
		return true
	}
	exe, err := os.Readlink(filepath.Join("/proc", pid, "exe"))
	return err == nil && filepath.Base(exe) == "sliver-server"
}
