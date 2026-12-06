package cmd

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/sliver"
)

func testSliverConfig(t *testing.T) *config.Config {
	t.Helper()
	base := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.Sliver.RootDir = filepath.Join(base, "sliver")
	cfg.Sliver.LogPath = filepath.Join(base, "sliver", "sliver-server.log")
	cfg.Sliver.BinaryPath = filepath.Join(base, "bin dir", "fake-c2-daemon")
	cfg.Sliver.Host = "127.0.0.1"
	cfg.Sliver.Port = 31337
	cfg.Sliver.Timeout = 5
	return cfg
}

func writeFakeSliverBinary(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexec sleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func withSliverRootConfig(t *testing.T, cfg *config.Config) {
	t.Helper()
	old := rootConfig
	rootConfig = cfg
	t.Cleanup(func() { rootConfig = old })
}

func TestSliverProviderResolvesDefaultAndCustomInstances(t *testing.T) {
	cfg := testSliverConfig(t)
	withSliverRootConfig(t, cfg)

	p, err := sliverProvider("")
	if err != nil {
		t.Fatalf("sliverProvider default: %v", err)
	}
	if p.Name() != sliver.DefaultName || p.RootDir() != cfg.Sliver.RootDir {
		t.Errorf("default provider = %q root %q", p.Name(), p.RootDir())
	}

	p, err = sliverProvider("redteam")
	if err != nil {
		t.Fatalf("sliverProvider custom: %v", err)
	}
	wantRoot := filepath.Join(cfg.Sliver.RootDir, "redteam")
	if p.RootDir() != wantRoot {
		t.Errorf("custom root = %q, want %q", p.RootDir(), wantRoot)
	}

	if _, err := sliverProvider("../escape"); err == nil {
		t.Fatal("sliverProvider accepted path traversal in --name")
	}
}

func TestDestroySliverNoInstance(t *testing.T) {
	cfg := testSliverConfig(t)
	withSliverRootConfig(t, cfg)
	p, err := sliverProvider("")
	if err != nil {
		t.Fatal(err)
	}
	err = destroySliver(p, true, bufio.NewReader(strings.NewReader("")))
	if err == nil || !strings.Contains(err.Error(), "no Sliver instance") {
		t.Fatalf("destroySliver error = %v", err)
	}
}

func TestPurgeSliverDataRequiresConfirmation(t *testing.T) {
	cfg := testSliverConfig(t)
	withSliverRootConfig(t, cfg)
	p, err := sliverProvider("")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.RootDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(p.RootDir(), "operator.cfg")
	if err := os.WriteFile(marker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := purgeSliverData(p, bufio.NewReader(strings.NewReader("n\n"))); err != nil {
		t.Fatalf("purge no: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("data deleted after negative confirmation: %v", err)
	}

	if err := purgeSliverData(p, bufio.NewReader(strings.NewReader("y\n"))); err != nil {
		t.Fatalf("purge yes: %v", err)
	}
	if _, err := os.Stat(p.RootDir()); !os.IsNotExist(err) {
		t.Fatalf("root still exists after confirmed purge: %v", err)
	}
}

func TestPurgeSliverDataSkipsLiveProcess(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process environment inspection is linux-only")
	}
	cfg := testSliverConfig(t)
	withSliverRootConfig(t, cfg)
	writeFakeSliverBinary(t, cfg.Sliver.BinaryPath)
	p, err := sliverProvider("")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	t.Cleanup(func() { _ = p.Destroy(context.Background()) })

	if err := purgeSliverData(p, bufio.NewReader(strings.NewReader("y\n"))); err != nil {
		t.Fatalf("purge live process: %v", err)
	}
	if _, err := os.Stat(p.RootDir()); err != nil {
		t.Fatalf("root was deleted while a live process used it: %v", err)
	}
}

func TestDestroySliverLifecycleStopsDaemonAndPurges(t *testing.T) {
	cfg := testSliverConfig(t)
	withSliverRootConfig(t, cfg)
	writeFakeSliverBinary(t, cfg.Sliver.BinaryPath)
	p, err := sliverProvider("")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	t.Cleanup(func() { _ = p.Destroy(context.Background()) })

	if err := destroySliver(p, true, bufio.NewReader(strings.NewReader("y\n"))); err != nil {
		t.Fatalf("destroySliver: %v", err)
	}
	_, state, err := p.TrackedState()
	if err != nil {
		t.Fatalf("TrackedState: %v", err)
	}
	if state != "absent" {
		t.Errorf("state = %q, want absent", state)
	}
	if _, err := os.Stat(p.RootDir()); !os.IsNotExist(err) {
		t.Errorf("root still exists after confirmed purge: %v", err)
	}
}
