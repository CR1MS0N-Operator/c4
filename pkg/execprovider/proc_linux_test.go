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
	if script := os.Getenv("ZOMBIE_HELPER_SCRIPT"); script != "" {
		child = exec.Command("python3", script)
	}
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

func startHelperZombieGroup(t *testing.T, extraEnv []string, minThreads int) (int, func()) {
	t.Helper()
	dir := t.TempDir()
	pidPath := filepath.Join(dir, "child.pid")
	helper := exec.Command(os.Args[0], "-test.run=TestZombieHelperProcess")
	helper.Env = append(os.Environ(),
		"GO_WANT_ZOMBIE_HELPER=1",
		"ZOMBIE_HELPER_PID_FILE="+pidPath,
	)
	helper.Env = append(helper.Env, extraEnv...)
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
				stat, statErr := readProcStat("/proc", pgid)
				if statErr == nil && stat.pgid == pgid && stat.state == 'Z' && stat.threads >= minThreads {
					return pgid, cleanup
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	cleanup()
	t.Fatal("helper did not leave the requested zombie process group")
	return 0, func() {}
}

func startZombieOnlyGroup(t *testing.T) (int, func()) {
	t.Helper()
	return startHelperZombieGroup(t, nil, 1)
}

func startThreadedZombieLeaderGroup(t *testing.T, script string, extraEnv ...string) (int, func()) {
	t.Helper()
	return startHelperZombieGroup(t, append([]string{"ZOMBIE_HELPER_SCRIPT=" + script}, extraEnv...), 2)
}

func TestEmptyProcScanDoesNotProveGroupGone(t *testing.T) {
	if _, err := groupHasLiveMembers(1 << 30); err == nil {
		t.Fatal("an empty scan after a positive presence probe must remain indeterminate, not prove absence")
	}
}

func TestProcessStatLiveKeepsZombieLeaderWithWorkersAlive(t *testing.T) {
	if !processStatLive(processStat{state: 'Z', threads: 2}) {
		t.Fatal("zombie leader with surviving worker threads must count as live")
	}
	if processStatLive(processStat{state: 'Z', threads: 1}) {
		t.Fatal("single-threaded fully dead zombie must not count as live")
	}
	if !processStatLive(processStat{state: 'S', threads: 1}) {
		t.Fatal("sleeping process must count as live")
	}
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

func writeThreadedZombieScript(t *testing.T, dir string) string {
	t.Helper()
	script := filepath.Join(dir, "threaded-zombie.py")
	if err := os.WriteFile(script, []byte(`import ctypes
import threading
import time

pthread = ctypes.CDLL(None)
pthread.pthread_exit.argtypes = [ctypes.c_void_p]

def worker():
    time.sleep(60)

threading.Thread(target=worker).start()
time.sleep(0.1)
pthread.pthread_exit(ctypes.c_void_p(0))
`), 0o600); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestDestroyKillsVerifiedZombieLeaderWithLiveWorker(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable for pthread regression helper")
	}
	dir := t.TempDir()
	script := writeThreadedZombieScript(t, dir)
	token := "threaded-token"
	pgid, cleanup := startThreadedZombieLeaderGroup(t, script, tokenEnvVar+"="+token)
	defer cleanup()
	if !groupExists(pgid) {
		t.Fatalf("zombie leader with a live worker was mistaken for a dead group")
	}

	cfgPath := filepath.Join(dir, "svc.yaml")
	if err := os.WriteFile(cfgPath, []byte("type: exec\nname: \"svc\"\nstart: \"true\"\ntimeout: 5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	pidPath := filepath.Join(dir, "svc.pid")
	if err := os.WriteFile(pidPath, []byte(fmt.Sprintf("%d %s\n", pgid, token)), 0o600); err != nil {
		t.Fatal(err)
	}
	p := New(*cfg)
	if err := p.Destroy(context.Background()); err != nil {
		t.Fatalf("Destroy verified zombie leader with live worker: %v", err)
	}
	if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
		t.Fatalf("verified threaded teardown record was not removed: %v", err)
	}
}

func TestDestroyPreservesUnverifiedZombieLeaderWithLiveWorker(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable for pthread regression helper")
	}
	dir := t.TempDir()
	script := writeThreadedZombieScript(t, dir)

	pgid, cleanup := startThreadedZombieLeaderGroup(t, script)
	defer cleanup()
	if !groupExists(pgid) {
		t.Fatalf("zombie leader with a live worker was mistaken for a dead group")
	}

	cfgPath := filepath.Join(dir, "svc.yaml")
	if err := os.WriteFile(cfgPath, []byte("type: exec\nname: \"svc\"\nstart: \"true\"\ntimeout: 5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	// The token is not actually in this synthetic process. Verification must
	// fail closed and preserve the record rather than signalling an unverified
	// group; the separate simple-zombie test covers record cleanup when the
	// whole group is dead.
	pidPath := filepath.Join(dir, "svc.pid")
	if err := os.WriteFile(pidPath, []byte(fmt.Sprintf("%d absent-token\n", pgid)), 0o600); err != nil {
		t.Fatal(err)
	}
	p := New(*cfg)
	if err := p.Destroy(context.Background()); err == nil {
		t.Fatal("Destroy signalled or discarded a live group whose token could not be verified")
	}
	if _, err := os.Stat(pidPath); err != nil {
		t.Fatalf("live unverified teardown record was removed: %v", err)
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
