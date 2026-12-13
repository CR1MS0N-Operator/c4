package provider

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestUnsafePurgePathRejectsOnlyBroadRoots(t *testing.T) {
	if !UnsafePurgePath(string(filepath.Separator)) {
		t.Fatal("filesystem root must be unsafe")
	}
	home, err := os.UserHomeDir()
	if err == nil && home != "" && !UnsafePurgePath(home) {
		t.Fatalf("home directory %q must be unsafe", home)
	}
	if temp := os.TempDir(); temp != "" && !UnsafePurgePath(temp) {
		t.Fatalf("temp directory %q must be unsafe", temp)
	}
	if home != "" {
		for _, name := range []string{".ssh", ".gnupg", ".c4", ".config"} {
			path := filepath.Join(home, name)
			if !UnsafePurgePath(path) {
				t.Fatalf("sensitive user root %q must be unsafe", path)
			}
		}
	}
	if runtime.GOOS != "windows" {
		for _, root := range []string{"/etc", "/usr/local", "/var/lib", "/var/lib/docker", "/opt", "/home/other-operator"} {
			if !UnsafePurgePath(root) {
				t.Fatalf("OS root %q must be unsafe", root)
			}
		}
		for _, path := range []string{"/var/lib/mythic-instance", "/home/other-operator/mythic-instance"} {
			if UnsafePurgePath(path) {
				t.Fatalf("instance path %q must be safe", path)
			}
		}
	}

	child := filepath.Join(t.TempDir(), "instance")
	if UnsafePurgePath(child) {
		t.Fatalf("instance path %q must be safe", child)
	}
}

func TestUnsafePurgePathResolvesSymlinkedAncestorsOfMissingPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a filesystem symlink")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	base := t.TempDir()
	link := filepath.Join(base, "home-link")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	missingSensitive := filepath.Join(link, ".ssh")
	if !UnsafePurgePath(missingSensitive) {
		t.Fatalf("missing path through symlinked home %q must resolve to sensitive ~/.ssh", missingSensitive)
	}
}

func TestResolveFilesystemPathFollowsSymlinkBeforeParentTraversal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a filesystem symlink")
	}
	cwd := t.TempDir()
	elsewhere := t.TempDir()
	if err := os.Mkdir(filepath.Join(elsewhere, "real"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(elsewhere, "real"), filepath.Join(cwd, "link")); err != nil {
		t.Fatal(err)
	}
	// filepath.Join would clean away the traversal before the filesystem can
	// follow link, so build the exact spelling the kernel is asked to resolve.
	got, err := ResolveFilesystemPath(cwd + string(filepath.Separator) + "link" + string(filepath.Separator) + ".." + string(filepath.Separator) + "missing")
	if err != nil {
		t.Fatalf("ResolveFilesystemPath: %v", err)
	}
	want := filepath.Join(elsewhere, "missing")
	if got != want {
		t.Fatalf("ResolveFilesystemPath = %q, want %q", got, want)
	}
}

func TestShellQuote(t *testing.T) {
	if got, want := ShellQuote("a'b"), `'a'"'"'b'`; got != want {
		t.Errorf("ShellQuote = %q, want %q", got, want)
	}
}
