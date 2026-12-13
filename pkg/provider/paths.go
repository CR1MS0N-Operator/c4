package provider

import (
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
)

// broadUnixPurgeRoots are OS-owned roots whose recursive removal can never
// be a provider-instance data purge. Instance data belongs in a child of one
// of these roots (for example /var/lib/mythic), not in the root itself.
var broadUnixPurgeRoots = []string{
	"/bin", "/boot", "/boot/efi", "/dev", "/etc", "/etc/pki", "/etc/ssh", "/etc/ssl",
	"/home", "/lib", "/lib64", "/media", "/mnt", "/opt", "/proc", "/root", "/run",
	"/sbin", "/srv", "/sys", "/usr", "/usr/bin", "/usr/lib", "/usr/local", "/usr/sbin", "/usr/share",
	"/var", "/var/cache", "/var/lib", "/var/log", "/var/run", "/var/spool", "/var/tmp",
	"/var/lib/containerd", "/var/lib/containers", "/var/lib/docker",
	"/Applications", "/Library", "/System", "/Users",
	"/private/etc", "/private/var",
}

// sensitiveHomePurgeNames are user-level security, configuration and personal-data
// roots that can never be one provider instance's data directory.
var sensitiveHomePurgeNames = []string{
	".aws", ".azure", ".c4", ".config", ".docker", ".gnupg", ".kube", ".local", ".ssh",
	"Desktop", "Documents", "Downloads", "Music", "Pictures", "Videos",
}

// UnsafePurgePath reports whether recursive deletion of path could destroy
// broad machine state rather than one provider instance. User-specific roots
// are resolved live instead of hardcoding machine paths; OS-owned roots are
// generic operating-system locations, not host-specific configuration.
func UnsafePurgePath(path string) bool {
	clean, err := ResolveFilesystemPath(path)
	if err != nil {
		// A path whose symlink chain or traversal cannot be verified is not a
		// safe recursive-deletion target.
		return true
	}
	if filepath.Dir(clean) == clean {
		return true
	}
	homes := map[string]bool{}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		homes[purgeCanonical(home)] = true
	}
	// os.UserHomeDir follows HOME on Unix, while tools such as Sliver use the
	// passwd entry. Protect both interpretations of the operator's home.
	if current, err := user.Current(); err == nil && current.HomeDir != "" {
		homes[purgeCanonical(current.HomeDir)] = true
	}
	for canonicalHome := range homes {
		if samePurgePath(clean, canonicalHome) {
			return true
		}
		for _, name := range sensitiveHomePurgeNames {
			if samePurgePath(clean, purgeCanonical(filepath.Join(canonicalHome, name))) {
				return true
			}
		}
	}
	for _, parent := range []string{"/home", "/Users"} {
		if directChildPath(clean, purgeCanonical(parent)) {
			return true
		}
	}
	if temp := os.TempDir(); temp != "" && samePurgePath(clean, purgeCanonical(temp)) {
		return true
	}
	for _, root := range broadUnixPurgeRoots {
		if samePurgePath(clean, purgeCanonical(root)) {
			return true
		}
	}
	for _, env := range []string{"SystemRoot", "ProgramFiles", "ProgramFiles(x86)", "ProgramData"} {
		if root := os.Getenv(env); root != "" && samePurgePath(clean, purgeCanonical(root)) {
			return true
		}
	}
	return false
}

func purgeCanonical(path string) string {
	if resolved, err := ResolveFilesystemPath(path); err == nil {
		return resolved
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return filepath.Clean(path)
}

func directChildPath(path, parent string) bool {
	if parent == "" || samePurgePath(path, parent) {
		return false
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		path = strings.ToLower(path)
		parent = strings.ToLower(parent)
	}
	rel, err := filepath.Rel(parent, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return !strings.Contains(rel, string(filepath.Separator))
}

func samePurgePath(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
