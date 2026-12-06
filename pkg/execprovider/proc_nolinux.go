//go:build unix && !linux

package execprovider

import "fmt"

// groupTokenMatch is unsupported off Linux: there is no portable way to read
// another process's environment. Destroy treats the verification error as
// fatal and leaves the group alone, per the fail-closed design — operators on
// non-Linux unix must tear down exec-provider processes manually.
func groupTokenMatch(pgid int, token string) (bool, error) {
	return false, fmt.Errorf("process group identity verification requires Linux (/proc)")
}
