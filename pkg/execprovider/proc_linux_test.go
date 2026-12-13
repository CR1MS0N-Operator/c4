//go:build linux

package execprovider

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestZombieHelperProcess is not a test in normal runs. It is re-executed as
// a helper process that starts a child in a new process group and deliberately
// never waits for it, leaving that child as a zombie-only process group.
func TestZombieHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_ZOMBIE_HELPER") != "1" {
		return
	}
	child := exec.Command("sh", "-c", "exit 0")
	child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := child.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "start zombie child: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(os.Getenv("ZOMBIE_HELPER_PID_FILE"), []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "record zombie child: %v\n", err)
		os.Exit(1)
	}
	time.Sleep(time.Minute)
	os.Exit(0)
}

func startZombieOnlyGroup(t *testing.T) (int, func()) {
	t.Helper()
	dir := t.TempDir()
	pidPath := filepath.Join(dir, "child.pid")
	helper := exec.Command(os.Args[0], "-test.run=TestZombieHelperProcess")
	helper.Env = append(os.Environ(),
		"GO_WANT_ZOMBIE_HELPER=1",
		"ZOMBIE_HELPER_PID_FILE="+pidPath,
	)
	if err := helper.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	cleanup := func() {
		_ = helper.Process.Kill()
		_ = helper.Wait()
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(pidPath)
		if err == nil {
			pgid, convErr := strconv.Atoi(strings.TrimSpace(string(data)))
			if convErr == nil && pgid > 0 {
				state, memberPgid, statErr := procStateAndPgid(pgid)
				if statErr == nil && memberPgid == pgid && state == 'Z' {
					return pgid, cleanup
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	cleanup()
	t.Fatal("helper did not leave a zombie in its own process group")
	return 0, func() {}
}

func TestZombieOnlyProcessGroupIsGone(t *testing.T) {
	pgid, cleanup := startZombieOnlyGroup(t)
	defer cleanup()

	if !groupProbeExists(syscall.Kill(-pgid, 0)) {
		t.Skipf("kernel does not preserve zombie group %d in this environment", pgid)
	}
	if groupExists(pgid) {
		t.Fatalf("zombie-only process group %d treated as live", pgid)
	}
}

func TestDestroyClearsZombieOnlyTrackedGroup(t *testing.T) {
	pgid, cleanup := startZombieOnlyGroup(t)
	defer cleanup()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "svc.yaml")
	if err := os.WriteFile(cfgPath, []byte("type: exec\nname: \"svc\"\nstart: \"true\"\ntimeout: 5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	pidPath := filepath.Join(dir, "svc.pid")
	if err := os.WriteFile(pidPath, []byte(fmt.Sprintf("%d token\n", pgid)), 0o600); err != nil {
		t.Fatal(err)
	}

	p := New(*cfg)
	if err := p.Destroy(context.Background()); err != nil {
		t.Fatalf("Destroy with zombie-only tracked group: %v", err)
	}
	if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
		t.Fatalf("zombie-only teardown record was not removed: %v", err)
	}
}
