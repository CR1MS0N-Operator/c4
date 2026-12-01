package cmd

import (
	"fmt"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/docker"
	"github.com/spf13/cobra"
)

// mythicProject returns the Compose project name for Mythic lifecycle
// commands: the --name flag when given, otherwise the C2 name ("mythic").
// deploy/start/stop/destroy all resolve the name through this helper so they
// always address the same Compose project.
func mythicProject(cmd *cobra.Command, c2 string) (string, error) {
	name, err := cmd.Flags().GetString("name")
	if err != nil {
		return "", err
	}
	if name == "" {
		name = c2
	}
	return name, nil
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

// mythicDataDir returns the configured Mythic data directory, expanded.
func mythicDataDir() (string, error) {
	if rootConfig == nil {
		return "", fmt.Errorf("config not loaded")
	}
	dir, err := config.ExpandPath(rootConfig.Mythic.DataDir)
	if err != nil {
		return "", err
	}
	return dir, nil
}
