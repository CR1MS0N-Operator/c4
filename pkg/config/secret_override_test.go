package config

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestApplySecretOverridesPrecedence(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "c4.toml")
	if err := os.WriteFile(cfgPath, []byte("[mythic]\nhasura_secret = \"from-toml\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(tmp, "hasura.secret")
	if err := os.WriteFile(secretPath, []byte("from-file\r\n"), 0o400); err != nil {
		t.Fatal(err)
	}

	// 1. Only TOML
	t.Setenv(EnvMythicHasuraSecretFile, "")
	t.Setenv(EnvMythicHasuraSecret, "")
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load TOML only: %v", err)
	}
	if cfg.Mythic.HasuraSecret != "from-toml" {
		t.Fatalf("secret = %q, want from-toml", cfg.Mythic.HasuraSecret)
	}

	// 2. Env overrides TOML
	t.Setenv(EnvMythicHasuraSecret, "from-env")
	cfg, err = Load(cfgPath)
	if err != nil {
		t.Fatalf("Load env override: %v", err)
	}
	if cfg.Mythic.HasuraSecret != "from-env" {
		t.Fatalf("secret = %q, want from-env", cfg.Mythic.HasuraSecret)
	}

	// 3. _FILE overrides both env and TOML (0400 read-only mount, CRLF trimmed)
	t.Setenv(EnvMythicHasuraSecretFile, secretPath)
	cfg, err = Load(cfgPath)
	if err != nil {
		t.Fatalf("Load _FILE override: %v", err)
	}
	if cfg.Mythic.HasuraSecret != "from-file" {
		t.Fatalf("secret = %q, want from-file", cfg.Mythic.HasuraSecret)
	}
}

func TestApplySecretOverridesFailsClosedOnBadFile(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "c4.toml")
	if err := os.WriteFile(cfgPath, []byte("[mythic]\nhasura_secret = \"fallback\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Missing file fails closed (no silent fallback)
	t.Setenv(EnvMythicHasuraSecretFile, filepath.Join(tmp, "missing.secret"))
	if _, err := Load(cfgPath); err == nil {
		t.Fatalf("expected missing secret file to fail closed")
	}

	// Insecure 0644 permissions fail closed on Unix
	if runtime.GOOS != "windows" {
		worldFile := filepath.Join(tmp, "world.secret")
		if err := os.WriteFile(worldFile, []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(worldFile, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv(EnvMythicHasuraSecretFile, worldFile)
		if _, err := Load(cfgPath); err == nil {
			t.Fatalf("expected 0644 secret file to fail closed")
		}
	}

	// Oversized file fails closed
	bigFile := filepath.Join(tmp, "big.secret")
	if err := os.WriteFile(bigFile, bytes.Repeat([]byte("a"), maxSecretFileBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvMythicHasuraSecretFile, bigFile)
	if _, err := Load(cfgPath); err == nil {
		t.Fatalf("expected oversized secret file to fail closed")
	}

	// Empty file fails closed
	emptyFile := filepath.Join(tmp, "empty.secret")
	if err := os.WriteFile(emptyFile, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvMythicHasuraSecretFile, emptyFile)
	if _, err := Load(cfgPath); err == nil {
		t.Fatalf("expected empty secret file to fail closed")
	}
}
