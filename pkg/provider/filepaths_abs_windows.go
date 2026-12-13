//go:build windows

package provider

import "path/filepath"

// Windows path normalization is volume-aware (rooted paths such as \foo and
// volume-relative paths such as C:foo cannot be handled by concatenating the
// process cwd), so keep the platform resolver there.
func makeAbsoluteFilesystemPath(path string) (string, error) {
	return filepath.Abs(path)
}
