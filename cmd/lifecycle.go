package cmd

import (
	"context"
	"fmt"
	"path/filepath"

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
	MountsInUse(ctx context.Context, path string) (bool, error)
}

// mythicProject returns the Compose project name for Mythic lifecycle
// commands: the --name flag value when given, otherwise the C2 name
// ("mythic"). deploy/start/stop/destroy all resolve the name through this
// helper so they always address the same Compose project.
func mythicProject(nameFlag, c2 string) string {
	if nameFlag != "" {
		return nameFlag
	}
	return c2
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

// mythicDataDir returns the configured Mythic data directory, expanded and
// resolved to an absolute path: docker reports bind-mount sources as absolute
// paths, so mount comparisons and deletion must agree on the same form.
func mythicDataDir() (string, error) {
	if rootConfig == nil {
		return "", fmt.Errorf("config not loaded")
	}
	dir, err := config.ExpandPath(rootConfig.Mythic.DataDir)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve Mythic data directory %q: %w", dir, err)
	}
	return abs, nil
}
