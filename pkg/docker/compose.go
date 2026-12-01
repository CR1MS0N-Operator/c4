// Package docker shells out to the docker compose CLI to manage C2 deployments.
package docker

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ComposeManager shells out to the docker compose CLI for lifecycle operations.
type ComposeManager struct {
	socket     string
	composeDir string
}

// NewComposeManager returns a new ComposeManager.
func NewComposeManager(socket string, composeDir string) *ComposeManager {
	return &ComposeManager{
		socket:     socket,
		composeDir: composeDir,
	}
}

// normalizeSocket converts a bare socket path (e.g. "/var/run/docker.sock")
// into a DOCKER_HOST URL. Values that already carry a scheme (unix://, tcp://,
// ssh://, npipe://) are returned unchanged.
func normalizeSocket(socket string) string {
	if socket == "" || strings.Contains(socket, "://") {
		return socket
	}
	return "unix://" + socket
}

func (m *ComposeManager) env() []string {
	env := os.Environ()
	if m.socket != "" {
		env = append(env, "DOCKER_HOST="+normalizeSocket(m.socket))
	}
	return env
}

func (m *ComposeManager) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose"}, args...)...)
	cmd.Env = m.env()
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("docker compose %v failed: %w\n%s", args, err, out.String())
	}
	return out.String(), nil
}

// ComposeFilePath resolves a local path to a compose file path.
// If localPath is a directory, appends docker-compose.yml.
func ComposeFilePath(localPath string) string {
	info, err := os.Stat(localPath)
	if err == nil && info.IsDir() {
		return filepath.Join(localPath, "docker-compose.yml")
	}
	return localPath
}

// Up runs docker compose up -d for the named project and compose file.
func (m *ComposeManager) Up(ctx context.Context, name, composeFile string) error {
	file := ComposeFilePath(composeFile)
	_, err := m.run(ctx, "-p", name, "-f", file, "up", "-d")
	return err
}

// Down runs docker compose down for the named project and compose file.
// When removeVolumes is true, named volumes declared in the compose file are
// removed as well (-v).
func (m *ComposeManager) Down(ctx context.Context, name, composeFile string, removeVolumes bool) error {
	file := ComposeFilePath(composeFile)
	args := []string{"-p", name, "-f", file, "down"}
	if removeVolumes {
		args = append(args, "-v")
	}
	_, err := m.run(ctx, args...)
	return err
}

// Ps returns the process status for the named project.
func (m *ComposeManager) Ps(ctx context.Context, name string) (string, error) {
	return m.run(ctx, "-p", name, "ps")
}

// Logs returns the logs for the named project.
func (m *ComposeManager) Logs(ctx context.Context, name string) (string, error) {
	return m.run(ctx, "-p", name, "logs")
}
