//go:build linux

package sliver

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

// defaultSliverHome resolves the same fallback root as upstream Sliver. The
// framework uses os/user.Current().HomeDir, not $HOME, so changing HOME must
// not make this purge check look in the wrong account-specific location.
func defaultSliverHome() (string, error) {
	current, err := user.Current()
	if err != nil {
		return "", fmt.Errorf("resolve current passwd user: %w", err)
	}
	if current.HomeDir == "" {
		return "", fmt.Errorf("current passwd user has no home directory")
	}
	path := filepath.Join(current.HomeDir, ".sliver")
	resolved, err := resolveFilesystemPath(path)
	if err != nil {
		return "", fmt.Errorf("resolve default Sliver home %q: %w", path, err)
	}
	return resolved, nil
}

// rootInUse inspects live process environments before deleting a Sliver root.
// A c4-managed daemon always carries SLIVER_ROOT_DIR; a sliver-server process
// without it can only use the framework's passwd-home .sliver default, which
// is checked after resolving that home symlink and conservatively by basename
// as well.
func rootInUse(root string) (bool, error) {
	return rootInUseWithDefaultHome(root, defaultSliverHome)
}

func rootInUseWithDefaultHome(root string, resolveDefaultHome func() (string, error)) (bool, error) {
	defaultHome := ""
	var defaultHomeErr error
	if resolved, err := resolveDefaultHome(); err != nil {
		defaultHomeErr = err
	} else {
		defaultHome = resolved
	}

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
		rootEmpty := false
		for _, item := range strings.Split(string(env), "\x00") {
			value, found := strings.CutPrefix(item, "SLIVER_ROOT_DIR=")
			if !found {
				continue
			}
			if value == "" {
				// Go's os.Getenv cannot distinguish an empty variable from an
				// unset one, so an empty value still means the framework default.
				rootEmpty = true
				continue
			}
			rootSet = true
			if !filepath.IsAbs(value) {
				cwd, err := os.Readlink(filepath.Join("/proc", entry.Name(), "cwd"))
				if err != nil {
					return false, fmt.Errorf("cannot resolve relative SLIVER_ROOT_DIR of live process %s: %w", entry.Name(), err)
				}
				// Join lexically without cleaning: a symlinked first component
				// must be followed before any later ".." is interpreted.
				value = joinRawPath(cwd, value)
			}
			// Overlap in either direction is unsafe: deleting a child inside an
			// active root removes state the daemon may write later, just as
			// deleting an ancestor removes the root itself. A root that cannot
			// be resolved is unknown, not clearance to delete.
			overlap, err := pathsOverlap(value, root)
			if err != nil {
				return false, fmt.Errorf("cannot resolve SLIVER_ROOT_DIR of live process %s: %w", entry.Name(), err)
			}
			if overlap {
				return true, nil
			}
		}
		if (!rootSet || rootEmpty) && processIsSliverServer(entry.Name()) {
			if filepath.Base(root) == ".sliver" {
				return true, nil
			}
			if defaultHomeErr != nil {
				return false, defaultHomeErr
			}
			if defaultHome != "" {
				overlap, err := pathsOverlap(defaultHome, root)
				if err != nil {
					return false, fmt.Errorf("compare default Sliver home with purge root: %w", err)
				}
				if overlap {
					return true, nil
				}
			}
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
