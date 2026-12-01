package docker

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeSocket(t *testing.T) {
	cases := map[string]string{
		"":                            "",
		"/var/run/docker.sock":        "unix:///var/run/docker.sock",
		"unix:///var/run/docker.sock": "unix:///var/run/docker.sock",
		"tcp://localhost:2375":        "tcp://localhost:2375",
		"ssh://user@host":             "ssh://user@host",
		// A bare host:port is a TCP endpoint per docker's own DOCKER_HOST
		// parsing, never a unix socket path.
		"localhost:2375":    "tcp://localhost:2375",
		"192.168.1.10:2376": "tcp://192.168.1.10:2376",
		"./relative.sock":   "unix://./relative.sock",
	}
	for in, want := range cases {
		if got := normalizeSocket(in); got != want {
			t.Errorf("normalizeSocket(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestComposeFilesDirDiscovery(t *testing.T) {
	dir := t.TempDir()

	// compose.yaml wins over docker-compose.yml per the compose spec.
	for _, name := range []string{"compose.yaml", "docker-compose.yml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("services: {}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := ComposeFiles(dir)
	if len(files) == 0 || files[0] != filepath.Join(dir, "compose.yaml") {
		t.Fatalf("ComposeFiles base = %v, want compose.yaml first", files)
	}

	// docker-compose.yaml-only install must be discovered too.
	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, "docker-compose.yaml"), []byte("services: {}"), 0o600); err != nil {
		t.Fatal(err)
	}
	files = ComposeFiles(dir2)
	if len(files) != 1 || files[0] != filepath.Join(dir2, "docker-compose.yaml") {
		t.Fatalf("ComposeFiles = %v, want docker-compose.yaml", files)
	}
}

func TestComposeFilesOverrideIncluded(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"compose.yaml", "compose.override.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("services: {}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := ComposeFiles(dir)
	if len(files) != 2 {
		t.Fatalf("ComposeFiles = %v, want base + override", files)
	}
	if files[1] != filepath.Join(dir, "compose.override.yaml") {
		t.Fatalf("override = %q, want compose.override.yaml", files[1])
	}
}

func TestComposeFilesExplicitFile(t *testing.T) {
	// A file path is used as-is; no override discovery applies.
	got := ComposeFiles("/some/path/custom.yml")
	if len(got) != 1 || got[0] != "/some/path/custom.yml" {
		t.Fatalf("ComposeFiles(file) = %v", got)
	}
}

func TestComposeFilesMissingDir(t *testing.T) {
	// A directory without compose files falls back to compose.yaml so the
	// error surfaces from docker compose itself.
	dir := t.TempDir()
	got := ComposeFiles(dir)
	if len(got) != 1 || got[0] != filepath.Join(dir, "compose.yaml") {
		t.Fatalf("ComposeFiles(empty dir) = %v", got)
	}
}
