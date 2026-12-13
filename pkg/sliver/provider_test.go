package sliver

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
)

func fakeSliverBinary(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "bin with spaces")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "fake-c2-daemon")
	script := "#!/bin/sh\nexec sleep 30\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func testConfig(t *testing.T) config.SliverConfig {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "root with spaces")
	return config.SliverConfig{
		BinaryPath: fakeSliverBinary(t),
		Host:       "127.0.0.1",
		Port:       31337,
		RootDir:    root,
		Timeout:    5,
	}
}

func TestValidateInstanceName(t *testing.T) {
	for _, name := range []string{"sliver", "alpha-1", "alpha_2", "alpha.3"} {
		if err := ValidateInstanceName(name); err != nil {
			t.Errorf("ValidateInstanceName(%q): %v", name, err)
		}
	}
	for _, name := range []string{"", "../evil", "a/b", "a\\b", "-alpha", ".alpha", "_alpha", "a b", strings.Repeat("a", 64)} {
		if err := ValidateInstanceName(name); err == nil {
			t.Errorf("ValidateInstanceName(%q) succeeded", name)
		}
	}
}

func TestInstanceConfigIsolatesNamedInstances(t *testing.T) {
	base := config.SliverConfig{
		RootDir: "/tmp/sliver-root",
		LogPath: "/tmp/sliver-root/sliver-server.log",
	}
	if got, _ := InstanceConfigWithBase(base, DefaultName); got != base {
		t.Errorf("default instance config changed: %+v", got)
	}
	got, _ := InstanceConfigWithBase(base, "redteam")
	if got.RootDir != base.RootDir+"-redteam" {
		t.Errorf("custom root = %q", got.RootDir)
	}
	if got.LogPath != "" {
		t.Errorf("custom instance inherited default log path %q", got.LogPath)
	}
	p := NewProvider("redteam", got)
	wantLog := filepath.Join(base.RootDir+"-redteam", "redteam.log")
	if p.LogPath() != wantLog {
		t.Errorf("custom log = %q, want %q", p.LogPath(), wantLog)
	}
}

func TestShellQuote(t *testing.T) {
	if got, want := shellQuote("a'b"), `'a'"'"'b'`; got != want {
		t.Errorf("shellQuote = %q, want %q", got, want)
	}
}

func TestStartCommandQuotesPathsAndIncludesDaemonFlags(t *testing.T) {
	cfg := testConfig(t)
	cfg.Host = "127.0.0.1"
	cfg.Port = 31337
	cfg.EnableWG = true
	p := NewProvider(DefaultName, cfg)
	cmd := p.startCommand()
	for _, want := range []string{
		"SLIVER_ROOT_DIR='" + cfg.RootDir + "'",
		"'" + cfg.BinaryPath + "' daemon",
		"--lhost '127.0.0.1'",
		"--lport 31337",
		"--enable-wg",
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("start command %q missing %q", cmd, want)
		}
	}
}

func TestConnectRejectsInvalidConfig(t *testing.T) {
	cfg := testConfig(t)
	cfg.Port = 0
	if err := NewProvider(DefaultName, cfg).Connect(context.Background()); err == nil {
		t.Fatal("Connect accepted port 0")
	}

	cfg = testConfig(t)
	cfg.RootDir = "relative"
	if err := NewProvider(DefaultName, cfg).Connect(context.Background()); err == nil {
		t.Fatal("Connect accepted relative root_dir")
	}

	cfg = testConfig(t)
	cfg.BinaryPath = filepath.Join(t.TempDir(), "missing")
	if err := NewProvider(DefaultName, cfg).Connect(context.Background()); err == nil {
		t.Fatal("Connect accepted missing binary")
	}

	cfg = testConfig(t)
	cfg.BinaryPath = filepath.Join("relative", "sliver-server")
	if err := NewProvider(DefaultName, cfg).Connect(context.Background()); err == nil {
		t.Fatal("Connect accepted relative binary path")
	}

	for _, root := range []string{string(filepath.Separator), os.TempDir()} {
		cfg = testConfig(t)
		cfg.RootDir = root
		if err := NewProvider(DefaultName, cfg).Connect(context.Background()); err == nil {
			t.Fatalf("Connect accepted unsafe root_dir %q", root)
		}
	}
}

func TestDeployTightensExistingSliverRoot(t *testing.T) {
	cfg := testConfig(t)
	if err := os.MkdirAll(cfg.RootDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cfg.RootDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := NewProvider(DefaultName, cfg)
	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	t.Cleanup(func() { _ = p.Destroy(context.Background()) })
	info, err := os.Stat(cfg.RootDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Fatalf("root mode = %o, want 700", got)
	}
}

func TestSliverProcessLifecycle(t *testing.T) {
	cfg := testConfig(t)
	p := NewProvider(DefaultName, cfg)
	ctx := context.Background()

	if err := p.Deploy(ctx); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	t.Cleanup(func() { _ = p.Destroy(context.Background()) })

	_, state, err := p.TrackedState()
	if err != nil {
		t.Fatalf("TrackedState: %v", err)
	}
	if state != "live" {
		t.Fatalf("state = %q, want live", state)
	}

	if err := p.Deploy(ctx); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("second Deploy error = %v, want already running", err)
	}

	health, err := p.Health(ctx)
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if health.Healthy {
		t.Fatalf("Health unexpectedly healthy before listener exists: %+v", health)
	}
	if !strings.Contains(health.Message, "daemon process running") {
		t.Errorf("Health message = %q", health.Message)
	}

	inUse, err := p.RootInUse()
	if err != nil {
		t.Fatalf("RootInUse: %v", err)
	}
	if !inUse {
		t.Fatal("RootInUse missed the live daemon process environment")
	}

	if err := p.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	_, state, err = p.TrackedState()
	if err != nil {
		t.Fatalf("TrackedState after stop: %v", err)
	}
	if state != "absent" {
		t.Fatalf("state after stop = %q, want absent", state)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		inUse, err = p.RootInUse()
		if err == nil && !inUse {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("RootInUse after stop: %v", err)
	}
	if inUse {
		t.Fatal("RootInUse still reports the stopped daemon")
	}
}

func TestDestroyIsIdempotentForStoppedInstance(t *testing.T) {
	p := NewProvider(DefaultName, testConfig(t))
	if err := p.Destroy(context.Background()); err != nil {
		t.Fatalf("Destroy absent instance: %v", err)
	}
	if err := p.Stop(context.Background()); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("Stop absent instance error = %v", err)
	}
}

func TestHealthUsesReachableTCPListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	cfg := testConfig(t)
	cfg.Port = port
	p := NewProvider(DefaultName, cfg)
	health, err := p.Health(context.Background())
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if !health.Healthy {
		t.Fatalf("Health = %+v, want healthy", health)
	}
	if !strings.Contains(health.Message, "not managed") {
		t.Errorf("Health message = %q, want unmanaged notice", health.Message)
	}
}

func TestWireGuardHealthDoesNotTCPProbe(t *testing.T) {
	cfg := testConfig(t)
	cfg.EnableWG = true
	p := NewProvider(DefaultName, cfg)
	health, err := p.Health(context.Background())
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if health.Healthy || !strings.Contains(health.Message, "cannot be TCP-probed") {
		t.Fatalf("Health = %+v, want unprobeable stopped daemon", health)
	}
}

func TestRootHasData(t *testing.T) {
	cfg := testConfig(t)
	p := NewProvider(DefaultName, cfg)
	has, err := p.RootHasData()
	if err != nil {
		t.Fatal(err)
	}
	if has {
		t.Fatal("missing root reported as data")
	}
	if err := os.MkdirAll(cfg.RootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	has, err = p.RootHasData()
	if err != nil {
		t.Fatal(err)
	}
	if has {
		t.Fatal("empty root reported as data")
	}
	if err := os.WriteFile(filepath.Join(cfg.RootDir, "server.yaml"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	has, err = p.RootHasData()
	if err != nil {
		t.Fatal(err)
	}
	if !has {
		t.Fatal("populated root not reported as data")
	}
}

func TestResolveFilesystemPathFollowsSymlinkBeforeDotDot(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "data")
	install := filepath.Join(data, "install")
	if err := os.MkdirAll(install, 0o700); err != nil {
		t.Fatal(err)
	}
	srv := filepath.Join(base, "srv")
	if err := os.MkdirAll(srv, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(install, filepath.Join(srv, "link")); err != nil {
		t.Fatal(err)
	}

	rawPath := srv + string(filepath.Separator) + "link" + string(filepath.Separator) + ".." + string(filepath.Separator) + "sliver"
	got, err := resolveFilesystemPath(rawPath)
	if err != nil {
		t.Fatalf("resolveFilesystemPath: %v", err)
	}
	want := filepath.Join(data, "sliver")
	if got != want {
		t.Fatalf("resolved path = %q, want %q", got, want)
	}
	if filepath.Clean(rawPath) == want {
		t.Fatal("test no longer distinguishes filesystem resolution from lexical cleaning")
	}
}

func TestNamedInstanceRejectsSymlinkOutsideExpectedRoot(t *testing.T) {
	base := t.TempDir()
	cfg := testConfig(t)
	cfg.RootDir = filepath.Join(base, "sliver")
	inst, _ := InstanceConfigWithBase(cfg, "redteam")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, inst.RootDir); err != nil {
		t.Fatal(err)
	}

	err := NewProvider("redteam", inst).Connect(context.Background())
	if err == nil {
		t.Fatal("Connect accepted a named root symlink outside its expected directory")
	}
	if !strings.Contains(err.Error(), "outside its expected instance directory") {
		t.Fatalf("Connect error = %v", err)
	}
}

func TestNamedInstanceRejectsRootReplacedBySymlinkAfterValidation(t *testing.T) {
	base := t.TempDir()
	cfg := testConfig(t)
	cfg.RootDir = filepath.Join(base, "sliver")
	inst, _ := InstanceConfigWithBase(cfg, "redteam")
	if err := os.MkdirAll(inst.RootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := NewProvider("redteam", inst)
	if err := p.Connect(context.Background()); err != nil {
		t.Fatalf("initial Connect: %v", err)
	}

	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(inst.RootDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, inst.RootDir); err != nil {
		t.Fatal(err)
	}
	if err := p.Connect(context.Background()); err == nil {
		t.Fatal("Connect accepted a named root replaced by an outside symlink")
	} else if !strings.Contains(err.Error(), "outside its expected instance directory") {
		t.Fatalf("Connect error = %v", err)
	}
}

func TestSamePathOrDescendant(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sliver")
	if !samePathOrDescendant(root, root) {
		t.Error("same root did not match")
	}
	if !samePathOrDescendant(filepath.Join(root, "child"), root) {
		t.Error("child root did not match")
	}
	if samePathOrDescendant(root+"-other", root) {
		t.Error("sibling root matched")
	}
}

func TestInstanceConfigResolvesTerminalDotBeforeDerivingSibling(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "sliver")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(t)
	cfg.RootDir = root + string(filepath.Separator) + "."
	inst, canonicalBase := InstanceConfigWithBase(cfg, "redteam")
	if canonicalBase != root {
		t.Fatalf("canonical base = %q, want %q", canonicalBase, root)
	}
	if want := root + "-redteam"; inst.RootDir != want {
		t.Fatalf("named root = %q, want %q", inst.RootDir, want)
	}
}

func TestInstanceConfigResolvesDefaultSymlinkBeforeDerivingSibling(t *testing.T) {
	base := t.TempDir()
	nominal := filepath.Join(base, "sliver")
	target := filepath.Join(base, "sliver-redteam")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, nominal); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(t)
	cfg.RootDir = nominal
	inst, canonicalBase := InstanceConfigWithBase(cfg, "redteam")
	if canonicalBase != target {
		t.Fatalf("canonical base = %q, want %q", canonicalBase, target)
	}
	if want := target + "-redteam"; inst.RootDir != want {
		t.Fatalf("named root = %q, want %q", inst.RootDir, want)
	}
	if err := NewProvider("redteam", inst, canonicalBase).Connect(context.Background()); err != nil {
		t.Fatalf("named root overlaps canonical default: %v", err)
	}
}

func TestDanglingSymlinkDotDotFailsClosed(t *testing.T) {
	base := t.TempDir()
	srv := filepath.Join(base, "srv")
	if err := os.MkdirAll(srv, 0o700); err != nil {
		t.Fatal(err)
	}
	missingTarget := filepath.Join(base, "missing", "install")
	if err := os.Symlink(missingTarget, filepath.Join(srv, "link")); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(t)
	cfg.RootDir = srv + string(filepath.Separator) + "link" + string(filepath.Separator) + ".." + string(filepath.Separator) + "sliver"
	_, err := NewProvider(DefaultName, cfg).RootHasData()
	if err == nil {
		t.Fatal("RootHasData accepted a dangling symlink in root_dir")
	}
	if !strings.Contains(err.Error(), "unavailable path") {
		t.Fatalf("RootHasData error = %v", err)
	}
}

func TestStopWorksAfterListenerConfigBecomesInvalid(t *testing.T) {
	cfg := testConfig(t)
	p := NewProvider(DefaultName, cfg)
	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	t.Cleanup(func() { _ = p.Destroy(context.Background()) })

	p.cfg.Tailscale = true
	p.cfg.EnableWG = true
	if err := p.Stop(context.Background()); err != nil {
		t.Fatalf("Stop after invalid listener edit: %v", err)
	}
	_, state, err := p.TrackedState()
	if err != nil {
		t.Fatalf("TrackedState: %v", err)
	}
	if state != "absent" {
		t.Fatalf("state = %q, want absent", state)
	}
}

func TestNamedInstanceDoesNotBorrowSharedTCPListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	cfg := testConfig(t)
	cfg.Port = port
	inst, base := InstanceConfigWithBase(cfg, "redteam")
	p := NewProvider("redteam", inst, base)
	health, err := p.Health(context.Background())
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if health.Healthy {
		t.Fatalf("named instance borrowed another instance's listener: %+v", health)
	}
	if !strings.Contains(health.Message, "another instance") {
		t.Fatalf("Health message = %q", health.Message)
	}
}

func TestRelativeRootStaysRelativeUntilValidationRejectsIt(t *testing.T) {
	cfg := testConfig(t)
	cfg.RootDir = filepath.Join("data", "sliver")
	inst, base := InstanceConfigWithBase(cfg, "redteam")
	if filepath.IsAbs(base) || filepath.IsAbs(inst.RootDir) {
		t.Fatalf("relative base was canonicalized before validation: base %q instance %q", base, inst.RootDir)
	}
	err := NewProvider("redteam", inst, base).Connect(context.Background())
	if err == nil || !strings.Contains(err.Error(), "must be an absolute path") {
		t.Fatalf("Connect error = %v", err)
	}
}

func TestFileSymlinkDotDotFailsClosed(t *testing.T) {
	base := t.TempDir()
	targetDir := filepath.Join(base, "target")
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	fileTarget := filepath.Join(targetDir, "marker")
	if err := os.WriteFile(fileTarget, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := filepath.Join(base, "srv")
	if err := os.MkdirAll(srv, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fileTarget, filepath.Join(srv, "link")); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(t)
	cfg.RootDir = srv + string(filepath.Separator) + "link" + string(filepath.Separator) + ".." + string(filepath.Separator) + "sliver"
	_, err := NewProvider(DefaultName, cfg).RootHasData()
	if err == nil {
		t.Fatal("RootHasData accepted traversal through a file symlink")
	}
	if !strings.Contains(err.Error(), "non-directory") {
		t.Fatalf("RootHasData error = %v", err)
	}
}
