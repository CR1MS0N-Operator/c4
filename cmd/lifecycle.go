package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/docker"
)

// composeControl is the slice of docker.ComposeManager the lifecycle commands
// use. It exists so tests can substitute a fake; *docker.ComposeManager
// satisfies it.
type composeControl interface {
	Up(ctx context.Context, name, composeFile string) error
	Down(ctx context.Context, name, composeFile string, removeVolumes bool) error
	Stop(ctx context.Context, name, composeFile string) error
	ProjectContainers(ctx context.Context, name string) ([]string, error)
	ProjectVolumes(ctx context.Context, name string) ([]string, error)
	RemoveRetiredVolumes(ctx context.Context, name, composeFile string) ([]string, error)
	MountsInUse(ctx context.Context, path string) (bool, error)
}

// instanceProject returns the Compose project name for lifecycle commands:
// the --name flag value when given, otherwise the C2 name. deploy/start,
// stop/destroy all resolve the name through this helper so they always
// address the same Compose project.
func instanceProject(nameFlag, c2 string) string {
	if nameFlag != "" {
		return nameFlag
	}
	return c2
}

// execProviderSelector parses the explicit exec-provider escape hatch used
// when a wrapper name collides with a native provider: exec/<name>. The
// stored provider name and its pid/log filenames remain unchanged.
func execProviderSelector(c2 string) (string, bool) {
	name, ok := strings.CutPrefix(c2, "exec/")
	return name, ok && name != ""
}

// mythicProject returns the Compose project name for Mythic lifecycle
// commands.
func mythicProject(nameFlag, c2 string) string {
	return instanceProject(nameFlag, c2)
}

// mythicCompose returns the compose manager and local path for the Mythic
// instance described by rootConfig.
func mythicCompose() (*docker.ComposeManager, string, error) {
	if rootConfig == nil {
		return nil, "", fmt.Errorf("config not loaded")
	}
	localPath := rootConfig.Mythic.LocalPath
	if localPath == "" {
		return nil, "", fmt.Errorf("mythic.local_path not set in config")
	}
	return docker.NewComposeManager(rootConfig.Docker.Socket, ""), localPath, nil
}

// mythicDataDir returns the configured Mythic data directory as the
// filesystem resolves it: docker reports bind-mount sources as resolved
// absolute paths, so mount comparison and deletion must use that same form.
// The empty configuration stays empty — resolving it lexically would target
// the working directory for deletion. Symlinks are resolved through the
// filesystem rather than lexically so a "link/.." pair follows the link
// before traversing, exactly as the kernel would. A directory that does not
// exist yet is returned unresolved: nothing can purge or mount it.
func mythicDataDir() (string, error) {
	if rootConfig == nil {
		return "", fmt.Errorf("config not loaded")
	}
	dir, err := config.ExpandPath(rootConfig.Mythic.DataDir)
	if err != nil {
		return "", err
	}
	if dir == "" {
		return "", nil
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		if os.IsNotExist(err) {
			// A directory that does not exist cannot be purged or mounted,
			// so resolution only needs the absolute form for consistent
			// reporting; lexical cleaning cannot mistarget anything.
			return filepath.Abs(dir)
		}
		return "", fmt.Errorf("resolve Mythic data directory %q: %w", dir, err)
	}
	abs, err := filepath.Abs(resolved)
	if err != nil {
		return "", fmt.Errorf("resolve Mythic data directory %q: %w", dir, err)
	}
	return abs, nil
}
