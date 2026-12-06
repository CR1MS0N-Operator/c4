//go:build !linux

package sliver

import "fmt"

func rootInUse(string) (bool, error) {
	return false, fmt.Errorf("process environment inspection is unsupported on this platform")
}
