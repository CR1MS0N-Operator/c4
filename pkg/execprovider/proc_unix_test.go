//go:build unix

package execprovider

import (
	"syscall"
	"testing"
)

func TestGroupProbeExistsTreatsPermissionAsExistence(t *testing.T) {
	if !groupProbeExists(nil) {
		t.Fatal("successful probe must report existence")
	}
	if !groupProbeExists(syscall.EPERM) {
		t.Fatal("EPERM must report existence, not an empty group")
	}
	if groupProbeExists(syscall.ESRCH) {
		t.Fatal("ESRCH must report absence")
	}
}
