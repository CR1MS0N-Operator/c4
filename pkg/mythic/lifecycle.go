package mythic

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/docker"
)

// composeBackend is the slice of docker.ComposeManager the Mythic lifecycle
// uses. It exists so tests can substitute a fake; *docker.ComposeManager
// satisfies it.
type composeBackend interface {
	Up(ctx context.Context, name, composeFile string) error
	Down(ctx context.Context, name, composeFile string, removeVolumes bool) error
	Stop(ctx context.Context, name, composeFile string) error
	ProjectContainers(ctx context.Context, name string) ([]string, error)
	ProjectRunningContainers(ctx context.Context, name string) ([]string, error)
	ProjectVolumes(ctx context.Context, name string) ([]string, error)
	RemoveRetiredVolumes(ctx context.Context, name, composeFile string) ([]string, error)
}

// LifecycleState describes the container state of the Mythic Compose project.
type LifecycleState string

// Mythic lifecycle states.
const (
	LifecycleNotDeployed LifecycleState = "not_deployed"
	LifecycleStopped     LifecycleState = "stopped"
	LifecycleDegraded    LifecycleState = "degraded"
	LifecycleRunning     LifecycleState = "running"
)

// LifecycleStatus is a point-in-time view of the Mythic Compose project.
// Containers counts every container carrying the project label, Running counts
// the subset currently running, and Volumes counts compose-labeled volumes.
type LifecycleStatus struct {
	State      LifecycleState
	Containers int
	Running    int
	Volumes    int
}

// Exists reports whether Docker still holds containers or volumes for the
// project. Volumes alone mean teardown work remains even though nothing runs.
func (s LifecycleStatus) Exists() bool {
	return s.Containers > 0 || s.Volumes > 0
}

// NewMythicProviderWithDocker creates a Mythic provider whose lifecycle
// operations shell out to docker compose through the given socket.
func NewMythicProviderWithDocker(name string, cfg config.C2Config, socket string) *MythicProvider {
	return newMythicProviderWithCompose(name, cfg, docker.NewComposeManager(socket, ""))
}

func newMythicProviderWithCompose(name string, cfg config.C2Config, compose composeBackend) *MythicProvider {
	return &MythicProvider{name: name, cfg: cfg, compose: compose}
}

func (p *MythicProvider) backend() composeBackend {
	if p.compose != nil {
		return p.compose
	}
	return docker.NewComposeManager("", "")
}

func (p *MythicProvider) backendForComposeFile() (composeBackend, string, error) {
	if p.cfg.LocalPath == "" {
		return nil, "", fmt.Errorf("mythic.local_path not set in config")
	}
	return p.backend(), p.cfg.LocalPath, nil
}

func (p *MythicProvider) up(ctx context.Context, operation string) error {
	backend, localPath, err := p.backendForComposeFile()
	if err != nil {
		return err
	}
	if err := backend.Up(ctx, p.name, localPath); err != nil {
		return fmt.Errorf("%s mythic compose project %q: %w", operation, p.name, err)
	}
	return nil
}

// Deploy brings up the Mythic Compose project, creating or updating its
// containers from the configured compose files.
func (p *MythicProvider) Deploy(ctx context.Context) error {
	return p.up(ctx, "deploy")
}

// Start brings up the Mythic Compose project after a stop. Docker Compose
// reconciles the declared services, so this intentionally uses the same
// idempotent operation as Deploy rather than only resuming existing containers.
func (p *MythicProvider) Start(ctx context.Context) error {
	return p.up(ctx, "start")
}

// Stop stops the Mythic Compose project while keeping containers, networks,
// volumes and data. Unlike compose itself, a project with no containers is an
// error instead of a silent no-op.
func (p *MythicProvider) Stop(ctx context.Context) error {
	backend, localPath, err := p.backendForComposeFile()
	if err != nil {
		return err
	}
	containers, err := backend.ProjectContainers(ctx, p.name)
	if err != nil {
		return fmt.Errorf("check mythic compose project %q: %w", p.name, err)
	}
	if len(containers) == 0 {
		return fmt.Errorf("no compose project %q found (nothing was stopped)", p.name)
	}
	if err := backend.Stop(ctx, p.name, localPath); err != nil {
		return fmt.Errorf("stop mythic compose project %q: %w", p.name, err)
	}
	return nil
}

// Status inspects Docker for the Mythic Compose project's lifecycle state.
// It deliberately does not require mythic.local_path: compose identifies the
// project by label, so status still works when the local checkout moved.
func (p *MythicProvider) Status(ctx context.Context) (*LifecycleStatus, error) {
	backend := p.backend()
	var containers, running, volumes []string
	var containersErr, runningErr, volumesErr error
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		containers, containersErr = backend.ProjectContainers(ctx, p.name)
	}()
	go func() {
		defer wg.Done()
		running, runningErr = backend.ProjectRunningContainers(ctx, p.name)
	}()
	go func() {
		defer wg.Done()
		volumes, volumesErr = backend.ProjectVolumes(ctx, p.name)
	}()
	wg.Wait()
	if containersErr != nil {
		return nil, fmt.Errorf("check mythic compose project %q: %w", p.name, containersErr)
	}
	if runningErr != nil {
		return nil, fmt.Errorf("check running containers of mythic compose project %q: %w", p.name, runningErr)
	}
	if volumesErr != nil {
		return nil, fmt.Errorf("check mythic compose project %q volumes: %w", p.name, volumesErr)
	}

	runningCount := len(running)
	// The two ps calls race a starting container; a running count can never
	// meaningfully exceed the all-containers count in one coherent status.
	if runningCount > len(containers) {
		runningCount = len(containers)
	}

	state := LifecycleNotDeployed
	switch {
	case len(containers) == 0:
		state = LifecycleStopped
	case runningCount == 0:
		state = LifecycleStopped
	case runningCount < len(containers):
		state = LifecycleDegraded
	default:
		state = LifecycleRunning
	}
	if len(containers) == 0 && len(volumes) == 0 {
		state = LifecycleNotDeployed
	}

	return &LifecycleStatus{
		State:      state,
		Containers: len(containers),
		Running:    runningCount,
		Volumes:    len(volumes),
	}, nil
}

// lookupProjectInventory reads the container and volume inventory that
// decides whether teardown has work to do. The Docker daemon queries are
// independent, so they run concurrently; callers still report container
// errors before volume errors as they did when the lookups were serial.
func lookupProjectInventory(ctx context.Context, backend composeBackend, name string) (containers, volumes []string, containerErr, volumeErr error) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		containers, containerErr = backend.ProjectContainers(ctx, name)
	}()
	go func() {
		defer wg.Done()
		volumes, volumeErr = backend.ProjectVolumes(ctx, name)
	}()
	wg.Wait()
	return containers, volumes, containerErr, volumeErr
}

// Destroy tears down the Mythic Compose project (containers, networks and
// named volumes) for this provider's instance name.
func (p *MythicProvider) Destroy(ctx context.Context) error {
	backend, localPath, err := p.backendForComposeFile()
	if err != nil {
		return err
	}
	// docker compose exits zero even when the project does not exist, so
	// verify there is something to destroy instead of a silent no-op.
	containers, volumes, containerErr, volumeErr := lookupProjectInventory(ctx, backend, p.name)
	if containerErr != nil {
		return fmt.Errorf("check mythic compose project %q: %w", p.name, containerErr)
	}
	if volumeErr != nil {
		return fmt.Errorf("check mythic compose project %q volumes: %w", p.name, volumeErr)
	}
	if len(containers) == 0 && len(volumes) == 0 {
		return fmt.Errorf("no compose project %q found (nothing was destroyed)", p.name)
	}
	return p.destroy(ctx, backend, localPath)
}

// DestroyAfterStatus tears down using a positive Status result the caller
// has just obtained. It exists for noninteractive flows that already paid
// for the inventory check; use Destroy when confirmation or another delay
// may have made that status stale.
func (p *MythicProvider) DestroyAfterStatus(ctx context.Context, status *LifecycleStatus) error {
	backend, localPath, err := p.backendForComposeFile()
	if err != nil {
		return err
	}
	if status == nil || !status.Exists() {
		return fmt.Errorf("no compose project %q found (nothing was destroyed)", p.name)
	}
	return p.destroy(ctx, backend, localPath)
}

func (p *MythicProvider) destroy(ctx context.Context, backend composeBackend, localPath string) error {
	if err := backend.Down(ctx, p.name, localPath, true); err != nil {
		return fmt.Errorf("destroy mythic compose project %q: %w", p.name, err)
	}
	// down -v removes only volumes declared in the current compose file;
	// retired volumes still carrying the project label are removed
	// explicitly — except volumes the effective compose model declares
	// external, which survive teardown by design — and anything left behind
	// is a teardown failure, not a quiet success.
	remaining, err := backend.RemoveRetiredVolumes(ctx, p.name, localPath)
	if err != nil {
		return fmt.Errorf("clean up leftover volumes of mythic compose project %q: %w", p.name, err)
	}
	if len(remaining) > 0 {
		return fmt.Errorf("destroy mythic compose project %q: volumes still present after teardown: %s", p.name, strings.Join(remaining, ", "))
	}
	return nil
}
