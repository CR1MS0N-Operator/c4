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
// ssh://, npipe://) are returned unchanged. A bare host:port is a TCP endpoint
// (matching docker's own DOCKER_HOST parsing), not a unix path.
func normalizeSocket(socket string) string {
	if socket == "" || strings.Contains(socket, "://") {
		return socket
	}
	if strings.HasPrefix(socket, "/") || strings.HasPrefix(socket, ".") {
		return "unix://" + socket
	}
	return "tcp://" + socket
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

// runDocker shells out to the docker CLI itself (not the compose subcommand).
func (m *ComposeManager) runDocker(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = m.env()
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("docker %v failed: %w\n%s", args, err, out.String())
	}
	return out.String(), nil
}

// composeBaseNames are the compose file names docker compose discovers, in
// priority order (compose.yaml first per the compose specification).
var composeBaseNames = []string{
	"compose.yaml",
	"compose.yml",
	"docker-compose.yaml",
	"docker-compose.yml",
}

// composeOverrideNames are the override file names, in priority order.
var composeOverrideNames = []string{
	"compose.override.yaml",
	"compose.override.yml",
	"docker-compose.override.yaml",
	"docker-compose.override.yml",
}

// ComposeFilePath resolves a local path to the base compose file. If
// localPath is a directory, the first existing standard compose file name in
// it wins; when none exists it falls back to compose.yaml so the error
// surfaces from docker compose itself.
func ComposeFilePath(localPath string) string {
	files := ComposeFiles(localPath)
	if len(files) == 0 {
		return localPath
	}
	return files[0]
}

// ComposeFiles resolves a local path to the ordered list of compose files to
// pass with -f: the base file plus its override file when one exists. Passing
// -f explicitly disables docker compose's own override discovery, so the
// override must be listed here or it is silently dropped. If localPath is a
// file it is used as-is with no override discovery.
func ComposeFiles(localPath string) []string {
	info, err := os.Stat(localPath)
	if err != nil || !info.IsDir() {
		return []string{localPath}
	}
	var base string
	for _, name := range composeBaseNames {
		candidate := filepath.Join(localPath, name)
		if _, err := os.Stat(candidate); err == nil {
			base = candidate
			break
		}
	}
	if base == "" {
		base = filepath.Join(localPath, "compose.yaml")
	}
	files := []string{base}
	for _, name := range composeOverrideNames {
		candidate := filepath.Join(localPath, name)
		if _, err := os.Stat(candidate); err == nil {
			files = append(files, candidate)
			break
		}
	}
	return files
}

func fileArgs(localPath string) []string {
	var args []string
	for _, f := range ComposeFiles(localPath) {
		args = append(args, "-f", f)
	}
	return args
}

// Up runs docker compose up -d for the named project and compose file.
func (m *ComposeManager) Up(ctx context.Context, name, composeFile string) error {
	args := append([]string{"-p", name}, fileArgs(composeFile)...)
	args = append(args, "up", "-d")
	_, err := m.run(ctx, args...)
	return err
}

// Down runs docker compose down for the named project and compose file.
// When removeVolumes is true, named volumes declared in the compose file are
// removed as well (-v).
func (m *ComposeManager) Down(ctx context.Context, name, composeFile string, removeVolumes bool) error {
	args := append([]string{"-p", name}, fileArgs(composeFile)...)
	args = append(args, "down")
	if removeVolumes {
		args = append(args, "-v")
	}
	_, err := m.run(ctx, args...)
	return err
}

// Stop runs docker compose stop for the named project: containers are stopped
// but kept, along with networks, volumes and data.
func (m *ComposeManager) Stop(ctx context.Context, name, composeFile string) error {
	args := append([]string{"-p", name}, fileArgs(composeFile)...)
	args = append(args, "stop")
	_, err := m.run(ctx, args...)
	return err
}

// ProjectContainers lists the container IDs belonging to the named compose
// project. A project that does not exist yields an empty list — docker
// compose exits zero either way, so callers must treat empty as "nothing
// there" rather than inferring success.
func (m *ComposeManager) ProjectContainers(ctx context.Context, name string) ([]string, error) {
	out, err := m.run(ctx, "-p", name, "ps", "-a", "-q")
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			ids = append(ids, line)
		}
	}
	return ids, nil
}

// MountsInUse reports whether any running container currently bind-mounts
// path or a path overlapping it (in either direction). Used before deleting
// host-side data directories.
func (m *ComposeManager) MountsInUse(ctx context.Context, path string) (bool, error) {
	out, err := m.runDocker(ctx, "ps", "-q")
	if err != nil {
		return false, err
	}
	var ids []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			ids = append(ids, line)
		}
	}
	if len(ids) == 0 {
		return false, nil
	}
	args := append([]string{"inspect", "--format", "{{range .Mounts}}{{.Source}}\n{{end}}"}, ids...)
	out, err = m.runDocker(ctx, args...)
	if err != nil {
		return false, err
	}
	clean := filepath.Clean(path)
	for _, line := range strings.Split(out, "\n") {
		src := strings.TrimSpace(line)
		if src == "" {
			continue
		}
		src = filepath.Clean(src)
		if src == clean || strings.HasPrefix(src, clean+string(os.PathSeparator)) || strings.HasPrefix(clean, src+string(os.PathSeparator)) {
			return true, nil
		}
	}
	return false, nil
}

// Ps returns the process status for the named project.
func (m *ComposeManager) Ps(ctx context.Context, name string) (string, error) {
	return m.run(ctx, "-p", name, "ps")
}

// Logs returns the logs for the named project.
func (m *ComposeManager) Logs(ctx context.Context, name string) (string, error) {
	return m.run(ctx, "-p", name, "logs")
}
