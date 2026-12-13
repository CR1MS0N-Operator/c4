//go:build unix

package execprovider

import (
	"errors"
	"fmt"
	"os"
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

func groupProbeExists(err error) bool {
	return err == nil || errors.Is(err, os.ErrPermission)
}

func groupExists(pgid int) bool {
	// EPERM still proves the group exists. Treating it as absence would let
	// Destroy discard the only teardown record for a group it cannot inspect.
	return groupProbeExists(syscall.Kill(-pgid, 0))
}

func lockProviderFile(file *os.File) error {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return errLifecycleBusy
	}
	if err != nil {
		return fmt.Errorf("lock lifecycle state: %w", err)
	}
	return nil
}

func unlockProviderFile(file *os.File) error {
	return errors.Join(
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN),
		file.Close(),
	)
}
