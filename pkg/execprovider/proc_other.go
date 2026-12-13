//go:build !unix

package execprovider

import (
	"fmt"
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

// groupTokenMatch is unsupported on non-unix platforms: there is no portable
// way to read another process's environment. Destroy treats the verification
// error as fatal and leaves the group alone — fail closed by design.
func groupTokenMatch(pgid int, token string) (bool, error) {
	return false, fmt.Errorf("process group identity verification requires Linux (/proc)")
}

func killPID(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

// The standard library has no portable interprocess lock on non-POSIX
// platforms. Lifecycle state there remains best-effort, as process-group
// identity verification already is.
func lockProviderFile(_ *os.File) error {
	return nil
}

func unlockProviderFile(file *os.File) error {
	return file.Close()
}
