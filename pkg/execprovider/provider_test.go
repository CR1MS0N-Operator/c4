package execprovider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLoad_ValidYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.yaml")
	if err := os.WriteFile(path, []byte(`
type: exec
name: "my-c2"
start: "echo start"
stop: "echo stop"
health:
  cmd: "echo ok"
timeout: 15
`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Name != "my-c2" {
		t.Errorf("Name = %q, want %q", cfg.Name, "my-c2")
	}
	if cfg.StartCmd != "echo start" {
		t.Errorf("StartCmd = %q", cfg.StartCmd)
	}
	if cfg.Timeout != 15 {
		t.Errorf("Timeout = %d, want 15", cfg.Timeout)
	}
}

func TestLoad_MissingName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.yaml")
	if err := os.WriteFile(path, []byte(`type: exec`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected error for missing name, got nil")
	}
}

func TestLoad_WrongType(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.yaml")
	if err := os.WriteFile(path, []byte(`
type: mythic
name: "oops"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected error for wrong type, got nil")
	}
}

func TestLoad_DefaultTimeout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.yaml")
	if err := os.WriteFile(path, []byte(`
type: exec
name: "defaults"
start: "echo"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Timeout != 30 {
		t.Errorf("Timeout = %d, want 30", cfg.Timeout)
	}
}

func TestLoadDir_EmptyDir(t *testing.T) {
	dir := t.TempDir()
	configs, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("LoadDir() error = %v", err)
	}
	if len(configs) != 0 {
		t.Errorf("got %d configs, want 0", len(configs))
	}
}

func TestLoadDir_PartialFailure(t *testing.T) {
	dir := t.TempDir()

	// Valid YAML
	valid := filepath.Join(dir, "good.yaml")
	if err := os.WriteFile(valid, []byte(`
type: exec
name: "good"
start: "echo good"
`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Invalid YAML (wrong type)
	invalid := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(invalid, []byte(`type: invalid`), 0o600); err != nil {
		t.Fatal(err)
	}

	// LoadDir should return partial results + error
	configs, err := LoadDir(dir)
	if err == nil {
		t.Fatal("expected error for partial failure, got nil")
	}
	if len(configs) != 1 {
		t.Errorf("got %d configs, want 1 (good.yaml)", len(configs))
	}
}

func TestEnvironWithoutRemovesExistingDeployToken(t *testing.T) {
	t.Setenv(tokenEnvVar, "operator-supplied")
	count := 0
	for _, entry := range environWithout(tokenEnvVar) {
		if strings.HasPrefix(entry, tokenEnvVar+"=") {
			count++
		}
	}
	if count != 0 {
		t.Fatalf("filtered environment still carries %d token entries", count)
	}
}

func TestConnect_MissingBinary(t *testing.T) {
	cfg := ExecConfig{
		Name:     "test",
		StartCmd: "./nonexistent-binary-xyz --flag",
		Timeout:  10,
	}
	p := New(cfg)
	if err := p.Connect(nil); err == nil {
		t.Fatal("expected error for missing binary, got nil")
	}
}

func TestConnectAcceptsQuotedAndAssignedShellCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("exec provider shell syntax requires sh")
	}
	for _, command := range []string{
		`"/bin/true"`,
		`C4_TEST_ASSIGNMENT=1 /bin/true`,
		`/bin/true >/dev/null`,
		`~/bin/svc`,
		`/bin/tr*`,
	} {
		p := New(ExecConfig{Name: "test", StartCmd: command})
		if err := p.Connect(context.Background()); err != nil {
			t.Errorf("Connect(%q): %v", command, err)
		}
	}
}

func TestConnectRejectsMalformedShellSyntax(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("exec provider shell syntax requires sh")
	}
	p := New(ExecConfig{Name: "test", StartCmd: "if true; then"})
	if err := p.Connect(context.Background()); err == nil {
		t.Fatal("malformed shell syntax must be rejected")
	}
}

func TestConnect_EmptyStartCmd(t *testing.T) {
	cfg := ExecConfig{Name: "test", StartCmd: ""}
	p := New(cfg)
	if err := p.Connect(nil); err == nil {
		t.Fatal("expected error for empty start command, got nil")
	}
}

func TestConnectWhitespaceStartCmdDoesNotPanic(t *testing.T) {
	p := New(ExecConfig{Name: "test", StartCmd: " \t\n"})
	if err := p.Connect(nil); err == nil {
		t.Fatal("expected error for whitespace-only start command, got nil")
	}
	if err := p.Deploy(context.Background()); err == nil {
		t.Fatal("expected deploy error for whitespace-only start command, got nil")
	}
}

func TestWhitespaceStopCmdIsNotASuccessfulTeardown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.yaml")
	p := New(ExecConfig{Name: "test", StopCmd: " \t\n", Timeout: 1, Path: path})
	err := p.Destroy(context.Background())
	if err == nil {
		t.Fatal("whitespace-only stop command must not report a successful destroy")
	}
	if !strings.Contains(err.Error(), "nothing to destroy") {
		t.Fatalf("Destroy error = %v", err)
	}
}

func TestWhitespaceHealthCmdIsNotHealthy(t *testing.T) {
	p := New(ExecConfig{Name: "test", Health: HealthConfig{Cmd: " \t\n"}})
	result, err := p.Health(context.Background())
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if result.Healthy {
		t.Fatal("whitespace-only health command must not report healthy")
	}
	if !strings.Contains(result.Message, "no health check configured") {
		t.Fatalf("health message = %q", result.Message)
	}
}

func TestLoadRejectsEscapingStateNames(t *testing.T) {
	for _, name := range []string{"../evil", "evil/../svc", "/tmp/evil", "svc//worker", "svc/./worker", "svc\nworker"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.yaml")
			content := "type: exec\nname: " + strconv.Quote(name) + "\nstart: \"true\"\n"
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil {
				t.Fatalf("Load accepted state-escaping name %q", name)
			}
		})
	}
}

func TestLoadAllowsHierarchicalStateNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.yaml")
	if err := os.WriteFile(path, []byte("type: exec\nname: \"exec/worker\"\nstart: \"true\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load rejected hierarchical name: %v", err)
	}
	if cfg.Name != "exec/worker" {
		t.Fatalf("Name = %q", cfg.Name)
	}
}

func TestKillProcessGroupReportsSurvivingGroup(t *testing.T) {
	ops := processGroupOps{
		exists:    func(int) bool { return true },
		terminate: func(int) error { return os.ErrPermission },
		kill:      func(int) error { return os.ErrPermission },
	}
	err := killProcessGroup(4321, 20*time.Millisecond, ops)
	if err == nil {
		t.Fatal("surviving process group must be an error")
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("error = %v, want permission cause", err)
	}
}

func TestKillProcessGroupSucceedsWhenTerminateClearsGroup(t *testing.T) {
	terminated := false
	killCalled := false
	ops := processGroupOps{
		exists: func(int) bool { return !terminated },
		terminate: func(int) error {
			terminated = true
			return nil
		},
		kill: func(int) error {
			killCalled = true
			return nil
		},
	}
	if err := killProcessGroup(4321, time.Second, ops); err != nil {
		t.Fatalf("killProcessGroup: %v", err)
	}
	if killCalled {
		t.Fatal("forced kill invoked after graceful termination cleared the group")
	}
}

func TestDeployNullLogDoesNotChangeDeviceMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell and null device path")
	}
	before, err := os.Stat(os.DevNull)
	if err != nil {
		t.Skipf("null device unavailable: %v", err)
	}
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "svc.yaml")
	if err := os.WriteFile(cfgPath, []byte("type: exec\nname: \"svc\"\nstart: \"sleep 30\"\ntimeout: 5\nlog_path: \""+os.DevNull+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	p := New(*cfg)
	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("Deploy with null log sink: %v", err)
	}
	defer func() { _ = p.Destroy(context.Background()) }()
	after, err := os.Stat(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	if after.Mode() != before.Mode() {
		t.Fatalf("null device mode changed from %v to %v", before.Mode(), after.Mode())
	}
	if err := p.Destroy(context.Background()); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
}

func TestOpenProviderLogRejectsUnsupportedDevice(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix device path")
	}
	if _, err := os.Stat("/dev/zero"); err != nil {
		t.Skip("/dev/zero unavailable")
	}
	file, err := openProviderLog("/dev/zero")
	if err == nil {
		if file != nil {
			_ = file.Close()
		}
		t.Fatal("accepted unsupported character device as a log sink")
	}
}

func TestProvider_NameType(t *testing.T) {
	cfg := ExecConfig{Name: "my-c2"}
	p := New(cfg)
	if p.Name() != "my-c2" {
		t.Errorf("Name() = %q", p.Name())
	}
	if p.Type() != "Exec" {
		t.Errorf("Type() = %q", p.Type())
	}
}

func TestLoad_NonexistentFile(t *testing.T) {
	if _, err := Load("/nonexistent/path.yaml"); err == nil {
		t.Fatal("expected error for nonexistent file, got nil")
	}
}

func TestLoadDir_NonexistentDir(t *testing.T) {
	configs, err := LoadDir("/nonexistent/dir")
	if err != nil {
		t.Fatalf("LoadDir() error = %v", err)
	}
	if len(configs) != 0 {
		t.Errorf("got %d configs, want 0", len(configs))
	}
}

func TestDeployTightensExistingLogFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("exec provider deployment uses POSIX shell commands")
	}
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "svc.yaml")
	logPath := filepath.Join(dir, "svc.log")
	if err := os.WriteFile(logPath, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	content := "type: exec\nname: \"svc\"\nstart: \"sleep 30\"\ntimeout: 5\nlog_path: " + strconv.Quote(logPath) + "\n"
	if err := os.WriteFile(cfgPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	p := New(*cfg)
	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	t.Cleanup(func() { _ = p.Destroy(context.Background()) })
	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("log mode = %o, want 600", got)
	}
}

func TestLifecycleLockRejectsConcurrentOperation(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("interprocess lifecycle locking is implemented with POSIX flock")
	}
	path := filepath.Join(t.TempDir(), "svc.yaml")
	p := New(ExecConfig{Name: "svc", StartCmd: "sleep 30", Timeout: 1, Path: path})
	unlock, err := p.lifecycleLock()
	if err != nil {
		t.Fatalf("lifecycleLock: %v", err)
	}
	defer unlock()
	if err := p.Deploy(context.Background()); !errors.Is(err, errLifecycleBusy) {
		t.Fatalf("Deploy error = %v, want lifecycle busy", err)
	}
	if err := p.Destroy(context.Background()); !errors.Is(err, errLifecycleBusy) {
		t.Fatalf("Destroy error = %v, want lifecycle busy", err)
	}
}

func TestDeployDetachedAndDestroyKillsGroup(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "svc.yaml")
	if err := os.WriteFile(cfgPath, []byte(`
type: exec
name: "svc"
start: "sleep 30 & sleep 30"
timeout: 5
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	p := New(*cfg)

	start := time.Now()
	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("Deploy blocked for %v; start should be detached", elapsed)
	}

	pidPath := filepath.Join(dir, "svc.pid")
	pgid, _, err := readPidFile(pidPath)
	if err != nil {
		t.Fatalf("parse pid file: %v", err)
	}
	if !groupExists(pgid) {
		t.Fatal("process group not running after Deploy")
	}
	// The start command spawns two sleeps; both share the group.
	if err := p.Destroy(context.Background()); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for groupExists(pgid) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if groupExists(pgid) {
		t.Fatal("process group still alive after Destroy")
	}
	if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
		t.Error("pid file not removed after Destroy")
	}
}

func TestDeployHierarchicalNameRecordsNestedPidFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("exec provider deployment uses POSIX shell commands")
	}
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "svc.yaml")
	if err := os.WriteFile(cfgPath, []byte(`
type: exec
name: "exec/worker"
start: "sleep 30"
timeout: 5
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	p := New(*cfg)
	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	pidPath := filepath.Join(dir, "exec", "worker.pid")
	if _, _, err := readPidFile(pidPath); err != nil {
		t.Fatalf("nested pid file not recorded: %v", err)
	}
	if err := p.Destroy(context.Background()); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
}

func TestDeployStartFailureReported(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(cfgPath, []byte(`
type: exec
name: "bad"
start: "exit 3"
timeout: 5
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	p := New(*cfg)
	if err := p.Deploy(context.Background()); err == nil {
		t.Fatal("expected error for failing start command, got nil")
	}
}

func TestDestroyNothingRunning(t *testing.T) {
	p := New(ExecConfig{Name: "ghost", Timeout: 1})
	// No stop command and no pid file (state dir may not exist).
	if err := p.Destroy(context.Background()); err == nil {
		t.Fatal("expected error when nothing to destroy, got nil")
	}
}

func TestDestroyStopFailureStillKillsGroup(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "svc.yaml")
	if err := os.WriteFile(cfgPath, []byte(`
type: exec
name: "svc"
start: "sleep 30"
stop: "exit 1"
timeout: 5
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	p := New(*cfg)
	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	pgid, _, err := readPidFile(filepath.Join(dir, "svc.pid"))
	if err != nil {
		t.Fatalf("parse pid file: %v", err)
	}

	err = p.Destroy(context.Background())
	if err == nil {
		t.Fatal("expected stop-command error, got nil")
	}
	deadline := time.Now().Add(3 * time.Second)
	for groupExists(pgid) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if groupExists(pgid) {
		t.Fatal("process group still alive after Destroy despite stop failure")
	}
}

func writeSvc(t *testing.T, dir, name, start, stop string) *Provider {
	t.Helper()
	cfgPath := filepath.Join(dir, name+".yaml")
	yaml := "type: exec\nname: \"" + name + "\"\nstart: \"" + start + "\"\ntimeout: 5\n"
	if stop != "" {
		yaml += "stop: \"" + stop + "\"\n"
	}
	if err := os.WriteFile(cfgPath, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	return New(*cfg)
}

func TestDeployRefusedWhileAlreadyRunning(t *testing.T) {
	dir := t.TempDir()
	p := writeSvc(t, dir, "svc", "sleep 30", "")
	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("first Deploy: %v", err)
	}
	defer func() { _ = p.Destroy(context.Background()) }()

	err := p.Deploy(context.Background())
	if err == nil {
		t.Fatal("second Deploy succeeded while first instance still running")
	}
	if !strings.Contains(err.Error(), "already running") {
		t.Fatalf("error = %q, want mention of already running", err)
	}
	// The original pid record must be intact — only one group is tracked.
	if _, _, err := readPidFile(filepath.Join(dir, "svc.pid")); err != nil {
		t.Fatalf("pid file corrupted by refused deploy: %v", err)
	}
}

// TestDeployTracksBackgroundingLauncher covers a start command that
// backgrounds a child and exits cleanly within the early-exit window: the
// child inherits the process group, so the group must still be recorded and
// teardown must kill it.
func TestDeployTracksBackgroundingLauncher(t *testing.T) {
	dir := t.TempDir()
	p := writeSvc(t, dir, "svc", "sleep 30 &", "")
	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	pgid, _, err := readPidFile(filepath.Join(dir, "svc.pid"))
	if err != nil {
		t.Fatalf("pid file not written for backgrounding launcher: %v", err)
	}
	if !groupExists(pgid) {
		t.Fatal("backgrounded child not running after Deploy")
	}
	if err := p.Destroy(context.Background()); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for groupExists(pgid) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if groupExists(pgid) {
		t.Fatal("backgrounded child still alive after Destroy")
	}
}

// TestDeployErrorsWhenLauncherDaemonizesWithoutStop covers a start command
// that fully exits leaving nothing in its group, with no stop command:
// teardown would be impossible, so Deploy must report it.
func TestDeployErrorsWhenLauncherDaemonizesWithoutStop(t *testing.T) {
	dir := t.TempDir()
	p := writeSvc(t, dir, "svc", "true", "")
	if err := p.Deploy(context.Background()); err == nil {
		t.Fatal("expected error when nothing is trackable and no stop command, got nil")
	}
}

// TestDestroyLeavesUnverifiedGroupAlone simulates pid reuse: the pid file
// points at a process group that does not carry this deploy's token. Destroy
// must refuse to signal it and keep the record.
func TestDestroyLeavesUnverifiedGroupAlone(t *testing.T) {
	dir := t.TempDir()
	p := writeSvc(t, dir, "svc", "sleep 30", "")

	// An unrelated process group run by someone else.
	foreign := exec.Command("sh", "-c", "sleep 60")
	detachCommand(foreign)
	if err := foreign.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = foreign.Process.Kill()
		_ = foreign.Wait()
	}()
	foreignPgid := foreign.Process.Pid

	// Record the foreign pgid with a token that matches nothing in it.
	pidPath := filepath.Join(dir, "svc.pid")
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(foreignPgid)+" deadbeef\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := p.Destroy(context.Background())
	if err == nil {
		t.Fatal("expected refusal error for unverifiable group, got nil")
	}
	if !groupExists(foreignPgid) {
		t.Fatal("foreign process group was signalled despite failed identity verification")
	}
	if _, statErr := os.Stat(pidPath); statErr != nil {
		t.Fatal("pid file removed even though the group was left running")
	}
}

// TestDeployKillsStartedProcessWhenPidWriteFails covers the case where the
// process starts but its pid file cannot be recorded: Deploy must kill the
// process rather than leave it running untracked.
func TestDeployKillsStartedProcessWhenPidWriteFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("chmod-based read-only dir is ineffective as root")
	}
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(stateDir, "svc.yaml")
	logPath := filepath.Join(dir, "svc.log")
	if err := os.WriteFile(cfgPath, []byte("type: exec\nname: \"svc\"\nstart: \"sleep 30\"\ntimeout: 5\nlog_path: \""+logPath+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	p := New(*cfg)

	// The pid file lands beside the YAML; make that directory unwritable
	// after the log file (elsewhere) can still be opened.
	if err := os.Chmod(stateDir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(stateDir, 0o700) }()

	err = p.Deploy(context.Background())
	if err == nil {
		t.Fatal("expected pid-write failure, got nil")
	}
	// The group id is unknown here, so scan /proc for any survivor carrying
	// a deploy token: tests run serially and prior tests destroy their
	// groups, so any hit is this test's leaked child. Unlike a host-wide
	// pgrep, this cannot confuse unrelated sleep processes with our own.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !anyTokenCarrier(t) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("started process survived pid-write failure")
}

// procCmdlineExists reports whether any live process's argv matches the given
// NUL-joined form exactly (e.g. "sleep\x0031" for `sleep 31`).
func procCmdlineExists(argv string) bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		if strings.TrimRight(string(raw), "\x00") == argv {
			return true
		}
	}
	return false
}

// anyTokenCarrier reports whether any live process carries a C4 deploy token
// in its environment.
func anyTokenCarrier(t *testing.T) bool {
	t.Helper()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Skipf("cannot scan /proc: %v", err)
	}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		env, err := os.ReadFile(filepath.Join("/proc", e.Name(), "environ"))
		if err != nil {
			continue
		}
		if strings.Contains(string(env), tokenEnvVar+"=") {
			return true
		}
	}
	return false
}

// probeScrubbingPremise verifies that this environment can produce a
// genuinely untrackable process group at all: it launches the same
// env-scrubbing chain the scrubbing tests use, with a probe token, and
// reports whether the token is entirely gone once the chain settles. On a
// system where a supervising shell always keeps the token alive the
// scrubbing hazard cannot occur, so the tests that depend on it are skipped
// rather than failed.
func probeScrubbingPremise(t *testing.T) (holds bool, detail string) {
	t.Helper()
	token := "probe" + strconv.FormatInt(time.Now().UnixNano(), 36)
	cmd := exec.Command("sh", "-c", "exec env -i sleep 36")
	cmd.Env = append(os.Environ(), tokenEnvVar+"="+token)
	detachCommand(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("probe start: %v", err)
	}
	go func() { _ = cmd.Wait() }()
	defer func() {
		_ = cmd.Process.Kill()
		terminateGroup(cmd.Process.Pid)
	}()
	time.Sleep(1200 * time.Millisecond)
	// A launcher that failed outright also leaves no token carriers, so
	// absence alone proves nothing: the premise only holds when the probe's
	// scrubbed workload is demonstrably alive (same pid, exec-replaced into
	// sleep) while carrying no token.
	if !pidAlive(cmd.Process.Pid) {
		return false, "probe chain did not survive; scrubbing cannot be evaluated here"
	}
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", cmd.Process.Pid)); err != nil || !strings.HasPrefix(string(data), "sleep") {
		return false, "probe chain did not exec into the scrubbed workload; scrubbing cannot be evaluated here"
	}
	carriers := tokenCarriers(token)
	if len(carriers) == 0 {
		return true, ""
	}
	return false, strings.Join(carriers, "; ")
}

// tokenCarriers lists every live process carrying the given token in its
// environment, as "pid=<pid> pgid=<pgid> argv=<argv>" descriptions.
func tokenCarriers(token string) []string {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return []string{"(cannot read /proc: " + err.Error() + ")"}
	}
	var out []string
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "environ"))
		if err != nil {
			continue
		}
		for _, entry := range strings.Split(string(raw), "\x00") {
			if strings.HasPrefix(entry, tokenEnvVar+"=") && (token == "" || entry == tokenEnvVar+"="+token) {
				cmdline, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
				out = append(out, fmt.Sprintf("pid=%d pgid=%d argv=%q", pid, procPgid(pid), strings.TrimRight(string(cmdline), "\x00")))
				break
			}
		}
	}
	return out
}

// TestDeployEnvScrubbingLauncherRolledBack covers a start command that execs
// a replacement with a sanitized environment: the deploy token never reaches
// the process group, so Deploy must kill the untrackable child and report
// failure instead of recording a group Destroy could never signal.
func TestDeployEnvScrubbingLauncherRolledBack(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process-group verification is Linux-only")
	}
	dir := t.TempDir()
	// The shell records its own pid before exec'ing the scrubbed replacement;
	// exec preserves the pid, so the file names the exact child this test
	// started and no host-wide process scan is needed.
	pidFile := filepath.Join(dir, "child.pid")
	start := "echo $$ > '" + pidFile + "'; exec env -i sleep 31"
	p := writeSvc(t, dir, "svc", start, "")

	holds, detail := probeScrubbingPremise(t)
	if !holds {
		t.Skipf("environment keeps the deploy token alive through the scrubbing chain (carriers: %s); the untrackable-group hazard cannot occur here", detail)
	}

	err := p.Deploy(context.Background())
	if err == nil {
		t.Fatalf("expected deploy failure for env-scrubbing launcher, got nil; token carriers now: %v", tokenCarriers(""))
	}
	if !strings.Contains(err.Error(), "scrubbed") {
		t.Fatalf("error = %q, want mention of environment scrubbing", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "svc.pid")); !os.IsNotExist(statErr) {
		t.Fatal("pid file written for an unverifiable group")
	}
	child := readRecordedPid(t, pidFile)
	deadline := time.Now().Add(3 * time.Second)
	for pidAlive(child) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if pidAlive(child) {
		t.Fatalf("scrubbed child pid %d survived rollback", child)
	}
}

// TestDeployEnvScrubbingDelayedTokenLoss covers a launcher that still
// carries the token at the first scan but re-execs scrubbed inside the
// settle window: only the confirmation scan catches it, so this test fails
// if the settle re-scan is removed. Timing: the first scan runs after the
// early-exit window (~500ms) and the settle scan 500ms later; the launcher
// scrubs at 750ms, between the two with margin on both sides.
func TestDeployEnvScrubbingDelayedTokenLoss(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process-group verification is Linux-only")
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	start := "echo $$ > '" + pidFile + "'; sleep 0.75; exec env -i sleep 33"
	p := writeSvc(t, dir, "svc", start, "")

	holds, detail := probeScrubbingPremise(t)
	if !holds {
		t.Skipf("scrubbing premise does not hold here: %s", detail)
	}

	err := p.Deploy(context.Background())
	if err == nil {
		t.Fatal("deploy must fail for a launcher that scrubs its token inside the settle window")
	}
	if !strings.Contains(err.Error(), "scrubbed") {
		t.Fatalf("error = %q, want mention of environment scrubbing", err)
	}
	child := readRecordedPid(t, pidFile)
	deadline := time.Now().Add(3 * time.Second)
	for pidAlive(child) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if pidAlive(child) {
		t.Fatalf("scrubbed child pid %d survived rollback", child)
	}
}

// readRecordedPid reads a pid a start command recorded with echo $$.

func readRecordedPid(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		raw, err := os.ReadFile(path)
		if err == nil {
			if pid, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && pid > 0 {
				return pid
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no pid recorded at %s", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// pidAlive reports whether a process with the given pid exists.
func pidAlive(pid int) bool {
	_, err := os.Stat(fmt.Sprintf("/proc/%d", pid))
	return err == nil
}

// TestDeployEnvScrubbingWithStopCommandSucceeds covers the same launcher with
// a configured stop command: teardown is the stop command's job, so Deploy
// succeeds but records no unverifiable pid file.
func TestDeployEnvScrubbingWithStopCommandSucceeds(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process-group verification is Linux-only")
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	start := "echo $$ > '" + pidFile + "'; exec env -i sleep 32"
	p := writeSvc(t, dir, "svc", start, "true")
	defer func() {
		// Kill exactly the child this test started: matching host-wide by
		// command line could terminate a parallel run's process instead.
		raw, err := os.ReadFile(pidFile)
		if err != nil {
			return
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil {
			return
		}
		cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err != nil || !strings.HasPrefix(string(cmdline), "sleep\x00") {
			return
		}
		if proc, err := os.FindProcess(pid); err == nil {
			_ = proc.Kill()
		}
	}()
	holds, detail := probeScrubbingPremise(t)
	if !holds {
		t.Skipf("environment keeps the deploy token alive through the scrubbing chain (carriers: %s); the untrackable-group hazard cannot occur here", detail)
	}

	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("Deploy with stop command should succeed: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "svc.pid")); !os.IsNotExist(statErr) {
		t.Fatalf("pid file written for an unverifiable group; token carriers now: %v", tokenCarriers(""))
	}
}
