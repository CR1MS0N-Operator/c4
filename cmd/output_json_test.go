package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/detect"
	"github.com/CR1MS0N-Operator/c4/pkg/output"
)

func captureJSONStdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	runErr := fn()
	_ = w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()
	return buf.String(), runErr
}

func TestStatusJSONEnvelopeOutput(t *testing.T) {
	origFmt := outputFormat
	origCfg := rootConfig
	origFile := cfgFile
	defer func() {
		outputFormat = origFmt
		rootConfig = origCfg
		cfgFile = origFile
	}()

	tmp := t.TempDir()
	cfgFile = filepath.Join(tmp, "c4.toml")
	rootConfig = config.DefaultConfig()
	outputFormat = "json"

	raw, err := captureJSONStdout(t, func() error {
		return statusCmd.RunE(statusCmd, []string{"havoc"})
	})
	if err != nil {
		t.Fatalf("status -o json error: %v", err)
	}

	var env output.Envelope[[]output.InstanceStatus]
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("invalid JSON from status -o json: %v\nraw:\n%s", err, raw)
	}
	if env.SchemaVersion != output.SchemaVersion {
		t.Errorf("schema_version = %q, want %q", env.SchemaVersion, output.SchemaVersion)
	}
	if env.Command != "status" {
		t.Errorf("command = %q, want status", env.Command)
	}
	if len(env.Data) != 1 || env.Data[0].Name != "havoc" || env.Data[0].ProviderKind != "unconfigured" {
		t.Errorf("unexpected status data: %#v", env.Data)
	}
}

func TestDetectJSONEnvelopeCompatAlias(t *testing.T) {
	origFmt := outputFormat
	origFile := cfgFile
	defer func() {
		outputFormat = origFmt
		cfgFile = origFile
	}()

	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	cfgFile = filepath.Join(tmp, ".c4", "c4.toml")
	outputFormat = "text"

	raw, err := captureJSONStdout(t, func() error {
		return runDetect(false, true)
	})
	if err != nil {
		t.Fatalf("detect --json error: %v", err)
	}

	var env output.Envelope[[]detect.DetectionResult]
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("invalid JSON from detect --json: %v\nraw:\n%s", err, raw)
	}
	if env.SchemaVersion != output.SchemaVersion || env.Command != "detect" {
		t.Errorf("unexpected envelope header: %#v", env)
	}
	if env.Data == nil {
		t.Errorf("detect data must be non-nil JSON array []")
	}
}

func TestDestroyJSONRequiresForce(t *testing.T) {
	origFmt := outputFormat
	defer func() { outputFormat = origFmt }()
	outputFormat = "json"

	_ = destroyCmd.Flags().Set("force", "false")
	err := destroyCmd.RunE(destroyCmd, []string{"mythic"})
	if err == nil {
		t.Fatalf("expected destroy -o json without --force to fail closed")
	}
}
