//go:build linux

package sliver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRootInUseProtectsSymlinkedDefaultSliverHome(t *testing.T) {
	sleepPath, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("sleep binary unavailable")
	}
	sleep, err := os.ReadFile(sleepPath)
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	binary := filepath.Join(binDir, "sliver-server")
	if err := os.WriteFile(binary, sleep, 0o700); err != nil {
		t.Fatal(err)
	}

	home := t.TempDir()
	target := filepath.Join(t.TempDir(), "sliver-home")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, ".sliver")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)

	cmd := exec.Command(binary, "30")
	env := os.Environ()
	filtered := env[:0]
	for _, item := range env {
		if !strings.HasPrefix(item, "SLIVER_ROOT_DIR=") {
			filtered = append(filtered, item)
		}
	}
	cmd.Env = filtered
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		inUse, err := rootInUse(target)
		if err != nil {
			// Some hardened runners hide even same-account process environments.
			// The indeterminate result is also protective because it blocks purge.
			if strings.Contains(err.Error(), "cannot inspect environment") {
				return
			}
			t.Fatalf("rootInUse: %v", err)
		}
		if inUse {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("unmanaged daemon using symlinked default home was not detected")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
