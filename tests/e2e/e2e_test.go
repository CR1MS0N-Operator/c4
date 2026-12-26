package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CR1MS0N-Operator/c4/pkg/detect"
	"github.com/CR1MS0N-Operator/c4/pkg/output"
)

func TestCLILifecycleAndJSONContractE2E(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("E2E exec-provider process-group test requires POSIX shell")
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	binDir := t.TempDir()
	c4Bin := filepath.Join(binDir, "c4")
	build := exec.Command("go", "build",
		"-ldflags", "-X github.com/CR1MS0N-Operator/c4/pkg/c4lib.Version=v0.2.0-e2e",
		"-o", c4Bin, ".")
	build.Dir = repoRoot
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build c4 binary: %v\n%s", err, out)
	}

	home := t.TempDir()
	customDir := filepath.Join(t.TempDir(), "custom-c4")
	cfgPath := filepath.Join(customDir, "c4.toml")
	run := func(args ...string) (string, string, error) {
		cmd := exec.Command(c4Bin, args...)
		cmd.Env = append(os.Environ(), "HOME="+home)
		var stdout, stderr strings.Builder
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}

	// 1. Version injection
	stdout, stderr, err := run("--version")
	if err != nil {
		t.Fatalf("--version failed: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(stdout, "v0.2.0-e2e") {
		t.Fatalf("--version = %q, want v0.2.0-e2e", stdout)
	}

	// 2. Init against custom --config path
	_, stderr, err = run("--config", cfgPath, "init", "--skip-detect")
	if err != nil {
		t.Fatalf("init failed: %v\nstderr: %s", err, stderr)
	}
	provDir := filepath.Join(customDir, "providers")
	if st, err := os.Stat(provDir); err != nil || !st.IsDir() {
		t.Fatalf("expected providers dir beside custom config: %v", err)
	}

	// 3. Configure a loopback-only synthetic exec provider
	providerYAML := `type: exec
name: loopbox
start: "sleep 30"
health:
  cmd: "true"
timeout: 5
`
	if err := os.WriteFile(filepath.Join(provDir, "loopbox.yaml"), []byte(providerYAML), 0o600); err != nil {
		t.Fatalf("write provider yaml: %v", err)
	}

	// 4. Deploy with -o json
	stdout, stderr, err = run("--config", cfgPath, "deploy", "loopbox", "-o", "json")
	if err != nil {
		t.Fatalf("deploy -o json failed: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	var depEnv output.Envelope[output.LifecycleResult]
	if err := json.Unmarshal([]byte(stdout), &depEnv); err != nil {
		t.Fatalf("deploy JSON unmarshal failed: %v\nstdout:\n%s", err, stdout)
	}
	if depEnv.SchemaVersion != "v1" || depEnv.Command != "deploy" || depEnv.Data.Status != "Running" {
		t.Fatalf("unexpected deploy envelope: %+v", depEnv)
	}
	t.Cleanup(func() {
		_, _, _ = run("--config", cfgPath, "destroy", "loopbox", "--force", "-o", "json")
	})

	// 5. Status with -o json
	stdout, stderr, err = run("--config", cfgPath, "status", "loopbox", "-o", "json")
	if err != nil {
		t.Fatalf("status -o json failed: %v\nstderr: %s", err, stderr)
	}
	var stEnv output.Envelope[[]output.InstanceStatus]
	if err := json.Unmarshal([]byte(stdout), &stEnv); err != nil {
		t.Fatalf("status JSON unmarshal failed: %v\nstdout:\n%s", err, stdout)
	}
	if stEnv.SchemaVersion != "v1" || len(stEnv.Data) != 1 || stEnv.Data[0].Name != "loopbox" || stEnv.Data[0].Status != "Running" {
		t.Fatalf("unexpected status envelope: %+v", stEnv)
	}

	// 6. Detect with -o json sees live tracked exec provider
	stdout, stderr, err = run("--config", cfgPath, "detect", "-o", "json")
	if err != nil {
		t.Fatalf("detect -o json failed: %v\nstderr: %s", err, stderr)
	}
	var detEnv output.Envelope[[]detect.DetectionResult]
	if err := json.Unmarshal([]byte(stdout), &detEnv); err != nil {
		t.Fatalf("detect JSON unmarshal failed: %v\nstdout:\n%s", err, stdout)
	}
	foundLive := false
	for _, r := range detEnv.Data {
		if r.Name == "loopbox" && r.Running {
			foundLive = true
		}
	}
	if !foundLive {
		t.Fatalf("expected detect -o json to report loopbox as running=true; got %+v", detEnv.Data)
	}

	// 7. Destroy with --force -o json tears down cleanly
	stdout, stderr, err = run("--config", cfgPath, "destroy", "loopbox", "--force", "-o", "json")
	if err != nil {
		t.Fatalf("destroy -o json failed: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	var dstEnv output.Envelope[output.LifecycleResult]
	if err := json.Unmarshal([]byte(stdout), &dstEnv); err != nil {
		t.Fatalf("destroy JSON unmarshal failed: %v\nstdout:\n%s", err, stdout)
	}
	if dstEnv.SchemaVersion != "v1" || dstEnv.Command != "destroy" || dstEnv.Data.Status != "Destroyed" {
		t.Fatalf("unexpected destroy envelope: %+v", dstEnv)
	}
	if _, err := os.Stat(filepath.Join(provDir, "loopbox.pid")); !os.IsNotExist(err) {
		t.Fatalf("expected loopbox.pid to be removed after destroy; stat err = %v", err)
	}
}
