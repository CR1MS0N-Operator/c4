//go:build unix && !linux

package execprovider

import (
	"errors"
	"os"
	"syscall"
)

func groupProbeExists(err error) bool {
	return err == nil || errors.Is(err, os.ErrPermission)
}

func groupExists(pgid int) bool {
	// EPERM still proves the group exists. Treating it as absence would let
	// Destroy discard the only teardown record for a group it cannot inspect.
	// Non-Linux Unix has no portable /proc scan for distinguishing zombie-only
	// groups, so this remains conservative there.
	return groupProbeExists(syscall.Kill(-pgid, 0))
}
