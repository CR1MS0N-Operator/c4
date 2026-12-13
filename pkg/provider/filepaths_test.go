package provider

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func requireSymlinkSupport(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires additional Windows privileges")
	}
}

func TestResolveFilesystemPathFollowsSymlinkAncestorForMissingTail(t *testing.T) {
	requireSymlinkSupport(t)
	base := t.TempDir()
	target := filepath.Join(base, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveFilesystemPath(filepath.Join(link, "missing", "child"))
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(target, "missing", "child")
	if got != want {
		t.Fatalf("resolved %q, want %q", got, want)
	}
}

func TestResolveFilesystemPathUsesKernelOrderForSymlinkBeforeParent(t *testing.T) {
	requireSymlinkSupport(t)
	base := t.TempDir()
	elsewhere := filepath.Join(base, "elsewhere")
	if err := os.Mkdir(elsewhere, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	sep := string(filepath.Separator)
	raw := link + sep + ".." + sep + "missing"
	got, err := ResolveFilesystemPath(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(elsewhere, "..", "missing")
	want = filepath.Clean(want)
	if got != want {
		t.Fatalf("resolved %q, want %q", got, want)
	}
}

func TestResolveFilesystemPathRejectsMissingComponentBeforeParent(t *testing.T) {
	base := t.TempDir()
	missing := filepath.Join(base, "missing")
	raw := missing + string(filepath.Separator) + ".." + string(filepath.Separator) + "child"
	if _, err := ResolveFilesystemPath(raw); err == nil {
		t.Fatal("accepted parent traversal through a component whose future symlink target is unknowable")
	}
}

func TestResolveFilesystemPathRejectsDanglingSymlink(t *testing.T) {
	requireSymlinkSupport(t)
	base := t.TempDir()
	link := filepath.Join(base, "link")
	if err := os.Symlink(filepath.Join(base, "missing"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveFilesystemPath(filepath.Join(link, "child")); err == nil {
		t.Fatal("accepted traversal through a dangling symlink")
	}
}

func TestResolveFilesystemPathRejectsTraversalThroughFile(t *testing.T) {
	base := t.TempDir()
	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveFilesystemPath(filepath.Join(file, "child")); err == nil {
		t.Fatal("accepted traversal through a regular file")
	}
}

func TestResolveFilesystemPathRejectsSymlinkLoop(t *testing.T) {
	requireSymlinkSupport(t)
	base := t.TempDir()
	a := filepath.Join(base, "a")
	b := filepath.Join(base, "b")
	if err := os.Symlink(b, a); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(a, b); err != nil {
		t.Fatal(err)
	}
	_, err := ResolveFilesystemPath(filepath.Join(a, "child"))
	if err == nil {
		t.Fatal("accepted a symlink loop")
	}
	if !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestJoinRawPathDoesNotCleanParentElement(t *testing.T) {
	sep := string(filepath.Separator)
	got := JoinRawPath("/one", ".."+sep+"two")
	if !strings.Contains(got, ".."+sep+"two") {
		t.Fatalf("JoinRawPath cleaned or dropped traversal: %q", got)
	}
}
