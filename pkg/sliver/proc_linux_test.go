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

func TestRootInUseProtectsChildOfConfiguredDaemonRoot(t *testing.T) {
	sleepPath := sliverSleepBinary(t)
	base := t.TempDir()
	daemonRoot := filepath.Join(base, "daemon")
	targetChild := filepath.Join(daemonRoot, "named-instance")
	if err := os.MkdirAll(targetChild, 0o700); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(sleepPath, "30")
	cmd.Env = envWithSliverRoot("SLIVER_ROOT_DIR=" + daemonRoot)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		inUse, err := rootInUse(targetChild)
		if err != nil {
			if strings.Contains(err.Error(), "cannot inspect environment") {
				t.Skip("runner hides process environments")
			}
			t.Fatalf("rootInUse: %v", err)
		}
		if inUse {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("daemon root overlapping the purge target as an ancestor was not detected")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRootInUseResolvesRelativeDaemonRootAgainstProcessCWD(t *testing.T) {
	sleepPath := sliverSleepBinary(t)
	base := t.TempDir()
	target := filepath.Join(base, "daemon", "named-instance")

	cmd := exec.Command(sleepPath, "30")
	cmd.Dir = base
	cmd.Env = envWithSliverRoot("SLIVER_ROOT_DIR=daemon")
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
			if strings.Contains(err.Error(), "cannot inspect environment") {
				t.Skip("runner hides process environments")
			}
			t.Fatalf("rootInUse: %v", err)
		}
		if inUse {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("relative daemon root was not resolved against the process working directory")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRootInUseRelativeRootFollowsSymlinkBeforeParentTraversal(t *testing.T) {
	sleepPath := sliverSleepBinary(t)
	cwd := t.TempDir()
	elsewhere := t.TempDir()
	if err := os.Mkdir(filepath.Join(elsewhere, "real"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(elsewhere, "real"), filepath.Join(cwd, "link")); err != nil {
		t.Fatal(err)
	}
	// Filesystem semantics resolve link first, so link/../daemon means
	// elsewhere/daemon — not cwd/daemon as lexical cleaning would produce.
	target := filepath.Join(elsewhere, "daemon", "named-instance")

	cmd := exec.Command(sleepPath, "30")
	cmd.Dir = cwd
	cmd.Env = envWithSliverRoot("SLIVER_ROOT_DIR=link/../daemon")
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
			if strings.Contains(err.Error(), "cannot inspect environment") {
				t.Skip("runner hides process environments")
			}
			t.Fatalf("rootInUse: %v", err)
		}
		if inUse {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("relative daemon root resolved parent traversal before following symlink")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRootInUseFailsClosedForUnresolvableDaemonRoot(t *testing.T) {
	sleepPath := sliverSleepBinary(t)
	base := t.TempDir()
	if err := os.Symlink(filepath.Join(base, "missing-target"), filepath.Join(base, "dangling")); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(sleepPath, "30")
	cmd.Env = envWithSliverRoot("SLIVER_ROOT_DIR=" + filepath.Join(base, "dangling"))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	_, err := rootInUse(filepath.Join(t.TempDir(), "instance"))
	if err == nil {
		t.Fatal("unresolvable daemon root must fail closed instead of clearing purge")
	}
	if !strings.Contains(err.Error(), "cannot resolve SLIVER_ROOT_DIR") && !strings.Contains(err.Error(), "cannot inspect environment") {
		t.Fatalf("rootInUse error = %v", err)
	}
}

func TestRootInUseProtectsSymlinkedDefaultSliverHome(t *testing.T) {
	binary := sliverSleepBinary(t)

	home := t.TempDir()
	target := filepath.Join(t.TempDir(), "sliver-home")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, ".sliver")); err != nil {
		t.Fatal(err)
	}
	resolveDefaultHome := func() (string, error) {
		return resolveFilesystemPath(filepath.Join(home, ".sliver"))
	}

	cmd := exec.Command(binary, "30")
	env := os.Environ()
	filtered := env[:0]
	for _, item := range env {
		if !strings.HasPrefix(item, "SLIVER_ROOT_DIR=") {
			filtered = append(filtered, item)
		}
	}
	// An explicitly empty variable exercises the same framework default as an
	// unset one because os.Getenv cannot distinguish the two in the daemon.
	cmd.Env = append(filtered, "SLIVER_ROOT_DIR=")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		inUse, err := rootInUseWithDefaultHome(target, resolveDefaultHome)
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

func sliverSleepBinary(t *testing.T) string {
	t.Helper()
	sleepPath, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("sleep binary unavailable")
	}
	sleep, err := os.ReadFile(sleepPath)
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "sliver-server")
	if err := os.WriteFile(binary, sleep, 0o700); err != nil {
		t.Fatal(err)
	}
	return binary
}

func envWithSliverRoot(item string) []string {
	env := os.Environ()
	filtered := env[:0]
	for _, existing := range env {
		if !strings.HasPrefix(existing, "SLIVER_ROOT_DIR=") {
			filtered = append(filtered, existing)
		}
	}
	return append(filtered, item)
}
