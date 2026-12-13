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
	wantRoot := cfg.Sliver.RootDir + "-redteam"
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

func TestDestroyDefaultSliverPreservesNamedInstanceData(t *testing.T) {
	cfg := testSliverConfig(t)
	withSliverRootConfig(t, cfg)
	p, err := sliverProvider("")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.RootDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.RootDir(), "default.cfg"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	namedRoot := cfg.Sliver.RootDir + "-redteam"
	if err := os.MkdirAll(namedRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	namedMarker := filepath.Join(namedRoot, "operator.cfg")
	if err := os.WriteFile(namedMarker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := destroySliver(p, true, bufio.NewReader(strings.NewReader("y\n"))); err != nil {
		t.Fatalf("destroySliver: %v", err)
	}
	if _, err := os.Stat(p.RootDir()); !os.IsNotExist(err) {
		t.Fatalf("default root still exists after confirmed purge: %v", err)
	}
	if _, err := os.Stat(namedMarker); err != nil {
		t.Fatalf("named instance data was removed by the default purge: %v", err)
	}
}

func TestStatusHasSliverInstanceNameFlag(t *testing.T) {
	if statusCmd.Flags().Lookup("name") == nil {
		t.Fatal("status command has no --name flag for named Sliver instances")
	}
}

func TestPurgeSliverDataUsesFilesystemSymlinkResolution(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "data")
	install := filepath.Join(data, "install")
	usedRoot := filepath.Join(data, "sliver")
	srv := filepath.Join(base, "srv")
	wrongRoot := filepath.Join(srv, "sliver")
	for _, dir := range []string{install, usedRoot, wrongRoot} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(install, filepath.Join(srv, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(usedRoot, "used.marker"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	wrongMarker := filepath.Join(wrongRoot, "wrong.marker")
	if err := os.WriteFile(wrongMarker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := testSliverConfig(t)
	cfg.Sliver.RootDir = srv + string(filepath.Separator) + "link" + string(filepath.Separator) + ".." + string(filepath.Separator) + "sliver"
	cfg.Sliver.LogPath = ""
	p := sliver.NewProvider(sliver.DefaultName, cfg.Sliver)
	if err := purgeSliverData(p, bufio.NewReader(strings.NewReader("y\n"))); err != nil {
		t.Fatalf("purgeSliverData: %v", err)
	}
	if _, err := os.Stat(usedRoot); !os.IsNotExist(err) {
		t.Fatalf("root used through symlink/.. was not purged: %v", err)
	}
	if _, err := os.Stat(wrongMarker); err != nil {
		t.Fatalf("lexically cleaned sibling was purged instead: %v", err)
	}
}

func TestDisplaySliverStatusUsesNamedInstanceProcessRecord(t *testing.T) {
	cfg := testSliverConfig(t)
	cfg.Sliver.EnableWG = true
	writeFakeSliverBinary(t, cfg.Sliver.BinaryPath)
	withSliverRootConfig(t, cfg)
	p, err := sliverProvider("redteam")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("deploy named instance: %v", err)
	}
	t.Cleanup(func() { _ = p.Stop(context.Background()) })

	out := captureStdout(t, func() { printHealthStatus(collectSliverStatus("redteam")) })
	text := string(out)
	if !strings.Contains(text, "redteam") || !strings.Contains(text, "Running") {
		t.Fatalf("named status output = %q", text)
	}
}

func TestDestroySliverDanglingSymlinkDoesNotPurgeLexicalFallback(t *testing.T) {
	base := t.TempDir()
	srv := filepath.Join(base, "srv")
	wrongRoot := filepath.Join(srv, "sliver")
	if err := os.MkdirAll(wrongRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	wrongMarker := filepath.Join(wrongRoot, "operator.cfg")
	if err := os.WriteFile(wrongMarker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	missingTarget := filepath.Join(base, "missing", "install")
	if err := os.Symlink(missingTarget, filepath.Join(srv, "link")); err != nil {
		t.Fatal(err)
	}

	cfg := testSliverConfig(t)
	cfg.Sliver.RootDir = srv + string(filepath.Separator) + "link" + string(filepath.Separator) + ".." + string(filepath.Separator) + "sliver"
	cfg.Sliver.LogPath = ""
	p := sliver.NewProvider(sliver.DefaultName, cfg.Sliver)
	err := destroySliver(p, true, bufio.NewReader(strings.NewReader("y\n")))
	if err == nil {
		t.Fatal("destroySliver accepted a dangling symlink in root_dir")
	}
	if _, statErr := os.Stat(wrongMarker); statErr != nil {
		t.Fatalf("lexical fallback was purged despite unresolved root: %v", statErr)
	}
}

func TestDestroySliverFileSymlinkDoesNotPurgeSibling(t *testing.T) {
	base := t.TempDir()
	targetDir := filepath.Join(base, "target")
	wrongRoot := filepath.Join(targetDir, "sliver")
	if err := os.MkdirAll(wrongRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	wrongMarker := filepath.Join(wrongRoot, "operator.cfg")
	if err := os.WriteFile(wrongMarker, []byte("x"), 0o600); err != nil {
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

	cfg := testSliverConfig(t)
	cfg.Sliver.RootDir = srv + string(filepath.Separator) + "link" + string(filepath.Separator) + ".." + string(filepath.Separator) + "sliver"
	cfg.Sliver.LogPath = ""
	p := sliver.NewProvider(sliver.DefaultName, cfg.Sliver)
	err := destroySliver(p, true, bufio.NewReader(strings.NewReader("y\n")))
	if err == nil {
		t.Fatal("destroySliver accepted traversal through a file symlink")
	}
	if _, statErr := os.Stat(wrongMarker); statErr != nil {
		t.Fatalf("sibling was purged despite invalid root traversal: %v", statErr)
	}
}
