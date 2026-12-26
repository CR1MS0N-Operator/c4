package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPayloadCommandRemovesUnimplementedGenerateStub(t *testing.T) {
	for _, sub := range payloadCmd.Commands() {
		if sub.Name() == "generate" {
			t.Fatalf("payload generate stub should be removed until implemented")
		}
	}
}

func TestProvidersDirResolvesBesideCustomConfig(t *testing.T) {
	orig := cfgFile
	defer func() { cfgFile = orig }()

	customDir := t.TempDir()
	cfgFile = filepath.Join(customDir, "c4.toml")

	got, err := providersDir()
	if err != nil {
		t.Fatalf("providersDir() error: %v", err)
	}
	want := filepath.Join(customDir, "providers")
	if got != want {
		t.Fatalf("providersDir() = %q, want %q", got, want)
	}

	if err := os.MkdirAll(want, 0o700); err != nil {
		t.Fatalf("mkdir providers: %v", err)
	}
	yamlData := []byte("type: exec\nname: custombox\nstart: \"sleep 1\"\n")
	if err := os.WriteFile(filepath.Join(want, "custombox.yaml"), yamlData, 0o600); err != nil {
		t.Fatalf("write provider yaml: %v", err)
	}

	loaded, err := loadExecProviders()
	if err != nil {
		t.Fatalf("loadExecProviders() error: %v", err)
	}
	if len(loaded) != 1 || loaded[0].Name() != "custombox" {
		t.Fatalf("loadExecProviders() = %#v, want [custombox]", loaded)
	}
}

func TestDetectApplyFlagHelpMatchesBehavior(t *testing.T) {
	f := detectCmd.Flags().Lookup("apply")
	if f == nil {
		t.Fatalf("missing --apply flag on detect command")
	}
	if strings.Contains(f.Usage, "c4.toml") {
		t.Fatalf("detect --apply usage still overstates c4.toml writes: %q", f.Usage)
	}
}
