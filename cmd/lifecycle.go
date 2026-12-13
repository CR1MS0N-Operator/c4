package cmd

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/docker"
	"github.com/CR1MS0N-Operator/c4/pkg/mythic"
)

// mythicLifecycle is the provider lifecycle used by destroy. The interface
// keeps confirmation and host-directory purge handling testable without
// invoking Docker.
type mythicLifecycle interface {
	Status(ctx context.Context) (*mythic.LifecycleStatus, error)
	Destroy(ctx context.Context) error
	DestroyAfterStatus(ctx context.Context, status *mythic.LifecycleStatus) error
}

// mountChecker is the mount-audit slice of docker.ComposeManager used before
// deleting the host-side Mythic data directory.
type mountChecker interface {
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

// mythicProject returns the Compose project name for Mythic lifecycle
// commands.
func mythicProject(nameFlag, c2 string) string {
	return instanceProject(nameFlag, c2)
}

// configuredMythicProvider returns the Mythic provider wired to the Docker
// socket selected in c4.toml. Commands that only need GraphQL use the same
// constructor so every Mythic path shares one configuration model.
func configuredMythicProvider(name string) (*mythic.MythicProvider, error) {
	if rootConfig == nil {
		return nil, fmt.Errorf("config not loaded")
	}
	return mythic.NewMythicProviderWithDocker(name, rootConfig.Mythic, rootConfig.Docker.Socket), nil
}

// mythicURLs returns the operator-facing Mythic web and GraphQL endpoints
// from configuration rather than assuming a loopback deployment.
func mythicURLs(cfg config.C2Config) (web, graphql string) {
	scheme := "http"
	if cfg.SSL {
		scheme = "https"
	}
	hostPort := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.APIPort))
	web = fmt.Sprintf("%s://%s", scheme, hostPort)
	return web, web + "/graphql/"
}

// mythicMountChecker returns the compose manager used to audit host bind
// mounts before the optional Mythic data-directory purge.
func mythicMountChecker() (mountChecker, error) {
	if rootConfig == nil {
		return nil, fmt.Errorf("config not loaded")
	}
	return docker.NewComposeManager(rootConfig.Docker.Socket, ""), nil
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
