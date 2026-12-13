package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/CR1MS0N-Operator/c4/pkg/detect"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
	"gopkg.in/yaml.v3"
)

func TestDetectedExecProviderYAMLEscapesDynamicFields(t *testing.T) {
	path := `/tmp/c2/quoted "path"/it's`
	res := detect.DetectionResult{Name: "havoc", Type: provider.TypeHavoc, Path: path}
	data, err := detectedExecProviderYAML(res)
	if err != nil {
		t.Fatalf("detectedExecProviderYAML: %v", err)
	}
	var cfg generatedExecProvider
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML does not round-trip: %v\n%s", err, data)
	}
	if cfg.Name != "havoc" {
		t.Fatalf("Name = %q", cfg.Name)
	}
	wantStart := "start havoc — configure me in " + path + "\n"
	if runtime.GOOS == "windows" {
		return
	}
	out, err := exec.Command("sh", "-c", cfg.StartCmd).Output()
	if err != nil {
		t.Fatalf("generated start command failed: %v", err)
	}
	if string(out) != wantStart {
		t.Fatalf("start output = %q, want %q", out, wantStart)
	}
}

func TestDetectedExecProviderYAMLRejectsUnsafeNames(t *testing.T) {
	for _, name := range []string{"bad\nname", "bad name", "../evil", "-leading"} {
		if _, err := detectedExecProviderYAML(detect.DetectionResult{Name: name, Type: provider.TypeHavoc}); err == nil {
			t.Errorf("generated provider accepted unsafe name %q", name)
		}
	}
}

func TestApplyDetectDoesNotWriteThroughProviderSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a filesystem symlink")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	providersDir := filepath.Join(home, ".c4", "providers")
	if err := os.MkdirAll(providersDir, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "escaped.yaml")
	if err := os.Symlink(outside, filepath.Join(providersDir, "havoc.yaml")); err != nil {
		t.Fatal(err)
	}

	if err := applyDetect([]detect.DetectionResult{{Name: "havoc", Type: provider.TypeHavoc, Path: "/tmp/havoc"}}); err != nil {
		t.Fatalf("applyDetect: %v", err)
	}
	if _, err := os.Lstat(outside); !os.IsNotExist(err) {
		t.Fatalf("provider write escaped through symlink; stat error = %v", err)
	}
}
