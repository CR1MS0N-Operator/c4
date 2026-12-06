//go:build unix

package execprovider

import (
	"os/exec"
	"syscall"
)

// detachCommand puts the command in its own process group so the whole group
// can be signalled later; the child's pid is then also its pgid.
func detachCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminateGroup(pgid int) error {
	return syscall.Kill(-pgid, syscall.SIGTERM)
}

func killGroup(pgid int) error {
	return syscall.Kill(-pgid, syscall.SIGKILL)
}

func groupExists(pgid int) bool {
	return syscall.Kill(-pgid, 0) == nil
}
