//go:build !windows

package provider

import "os"

// makeAbsoluteFilesystemPath makes a relative path absolute without cleaning
// its remaining components. filepath.Abs would lexically remove link/.. before
// the resolver had a chance to follow link in kernel order.
func makeAbsoluteFilesystemPath(path string) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return JoinRawPath(cwd, path), nil
}
