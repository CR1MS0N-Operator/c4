//go:build !unix

package execprovider

import (
	"os"
	"os/exec"
)

// detachCommand is a no-op on platforms without POSIX process groups.
func detachCommand(cmd *exec.Cmd) {}

func terminateGroup(pgid int) error {
	return killPID(pgid)
}

func killGroup(pgid int) error {
	return killPID(pgid)
}

func groupExists(pgid int) bool {
	_, err := os.FindProcess(pgid)
	return err == nil
}

func killPID(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
