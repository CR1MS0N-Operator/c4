// Package adaptix implements the AdaptixC2 provider lifecycle.
package adaptix

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/docker"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
	"gopkg.in/yaml.v3"
)

const (
	// BuildProfile is AdaptixC2's compose profile that compiles the server
	// and extenders and copies the artifacts into AdaptixServer/server-dist.
	BuildProfile = "build-server-ext"
	// RuntimeProfile is AdaptixC2's compose profile for the long-running
	// teamserver container.
	RuntimeProfile = "runtime"
	// RuntimeService is the only service c4 treats as the Adaptix instance.
	RuntimeService = "adaptix-server-runtime"
	// BuildService is the one-shot server/extender extraction service.
	BuildService = "server-ext-builder"
	// runtimeProfileTarget is the path Adaptix reads inside its runtime container.
	runtimeProfileTarget = "/app/profile.yaml"
)

// composeControl is the slice of docker.ComposeManager the provider uses.
// It exists so lifecycle tests can substitute a fake; *docker.ComposeManager
// satisfies it.
type composeControl interface {
	Build(ctx context.Context, name, composeFile string) error
	UpOnce(ctx context.Context, name, composeFile string) error
	Up(ctx context.Context, name, composeFile string) error
	Down(ctx context.Context, name, composeFile string, removeVolumes bool) error
	Stop(ctx context.Context, name, composeFile string) error
	ProjectContainers(ctx context.Context, name string) ([]string, error)
	ProjectVolumes(ctx context.Context, name string) ([]string, error)
	ExternalVolumes(ctx context.Context, name, composeFile string) (map[string]bool, error)
	ServiceVolumeSource(ctx context.Context, name, composeFile, service, target string) (string, error)
	ContainerMountSource(ctx context.Context, containerID, target string) (string, error)
	ProjectContainerStates(ctx context.Context, name string) ([]docker.ContainerState, error)
}

// LifecycleStatus describes the Adaptix runtime container in one Compose
// project. Deployed distinguishes "no project" from a deployed but stopped
// or degraded runtime. Address is populated only when the caller asks for
// it with StatusWithAddress.
type LifecycleStatus struct {
	Deployed bool
	Status   provider.Status
	Message  string
	Address  string
}

// AdaptixProvider manages an AdaptixC2 source checkout through its upstream
// Docker Compose file.
type AdaptixProvider struct {
	name    string
	cfg     config.AdaptixConfig
	builder composeControl
	runtime composeControl
}

// NewAdaptixProvider creates a provider whose build and runtime compose
// operations stay in their respective upstream profiles.
func NewAdaptixProvider(name string, cfg config.AdaptixConfig, socket string) *AdaptixProvider {
	return &AdaptixProvider{
		name:    name,
		cfg:     cfg,
		builder: docker.NewComposeManagerWithProfiles(socket, "", []string{BuildProfile}),
		runtime: docker.NewComposeManagerWithProfiles(socket, "", []string{RuntimeProfile}),
	}
}

// Type returns the provider type.
func (p *AdaptixProvider) Type() provider.Type {
	return provider.TypeAdaptix
}

// Name returns the Compose project name for this instance.
func (p *AdaptixProvider) Name() string {
	return p.name
}

// LocalPath returns the configured AdaptixC2 checkout path.
func (p *AdaptixProvider) LocalPath() string {
	return p.cfg.LocalPath
}

// Connect validates the provider configuration. Adaptix lifecycle status is
// read from Docker rather than an API connection, so this does not perform
// network I/O.
func (p *AdaptixProvider) Connect(_ context.Context) error {
	if p.cfg.LocalPath == "" {
		return fmt.Errorf("adaptix.local_path not set in config")
	}
	return nil
}

// Disconnect is a no-op because Adaptix lifecycle operations are stateless
// docker invocations.
func (p *AdaptixProvider) Disconnect(_ context.Context) error {
	return nil
}

func (p *AdaptixProvider) validateComposeCheckout() error {
	if p.cfg.LocalPath == "" {
		return fmt.Errorf("adaptix.local_path not set in config")
	}
	info, err := os.Stat(p.cfg.LocalPath)
	if err != nil {
		return fmt.Errorf("adaptix.local_path %q is not accessible: %w", p.cfg.LocalPath, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("adaptix.local_path %q is not a directory containing an AdaptixC2 checkout", p.cfg.LocalPath)
	}
	composeFile := docker.ComposeFilePath(p.cfg.LocalPath)
	if _, err := os.Stat(composeFile); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("adaptix.local_path %q does not contain a Docker Compose file", p.cfg.LocalPath)
		}
		return fmt.Errorf("check Adaptix Compose file %q: %w", composeFile, err)
	}
	return nil
}

// Deploy builds the Adaptix server and extenders, extracts them into the
// checkout's server-dist directory, removes the one-shot builder project and
// starts the runtime profile. The build steps mirror upstream AdaptixC2's
// docker-build-server-ext and docker-up Makefile targets while keeping every
// step in the same explicitly named Compose project.
func (p *AdaptixProvider) Deploy(ctx context.Context) error {
	if err := p.validateComposeCheckout(); err != nil {
		return err
	}

	if err := p.builder.Build(ctx, p.name, p.cfg.LocalPath); err != nil {
		return fmt.Errorf("build Adaptix server and extenders: %w", err)
	}
	if err := p.builder.UpOnce(ctx, p.name, p.cfg.LocalPath); err != nil {
		cleanupErr := p.builder.Down(ctx, p.name, p.cfg.LocalPath, false)
		if cleanupErr != nil {
			return fmt.Errorf("extract Adaptix build artifacts: %w (cleanup of build containers also failed: %v)", err, cleanupErr)
		}
		return fmt.Errorf("extract Adaptix build artifacts: %w", err)
	}
	if err := p.builder.Down(ctx, p.name, p.cfg.LocalPath, false); err != nil {
		return fmt.Errorf("clean up Adaptix build containers: %w", err)
	}
	if err := p.validateBuildArtifacts(); err != nil {
		return fmt.Errorf("extract Adaptix build artifacts: %w", err)
	}
	if err := p.validateRuntimeProfile(ctx); err != nil {
		return fmt.Errorf("validate Adaptix runtime profile: %w", err)
	}
	// The runtime image copies server-dist at image-build time. docker
	// compose up alone reuses the existing image even when those files
	// change, so deploy must build the runtime explicitly before starting it.
	if err := p.runtime.Build(ctx, p.name, p.cfg.LocalPath); err != nil {
		return fmt.Errorf("build Adaptix runtime image: %w", err)
	}
	if err := p.runtime.Up(ctx, p.name, p.cfg.LocalPath); err != nil {
		return fmt.Errorf("start Adaptix runtime: %w", err)
	}
	return nil
}

// validateBuildArtifacts verifies the files the runtime image copies out of
// server-dist. Upstream's extraction command ends in "|| true", so a failed
// copy can otherwise surface much later as an opaque runtime image build
// failure or, worse, a deployment reported successful without a usable server.
func (p *AdaptixProvider) validateBuildArtifacts() error {
	dist := filepath.Join(p.cfg.LocalPath, "AdaptixServer", "server-dist")
	regularFiles := []string{"adaptixserver", "profile.yaml", "404page.html", "ssl_gen.sh"}
	for _, name := range regularFiles {
		path := filepath.Join(dist, name)
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("required artifact %q is unavailable: %w", path, err)
		}
		if info.IsDir() || info.Size() == 0 {
			return fmt.Errorf("required artifact %q is empty or not a regular file", path)
		}
	}
	if info, err := os.Stat(filepath.Join(dist, "extenders")); err != nil {
		return fmt.Errorf("required artifact directory %q is unavailable: %w", filepath.Join(dist, "extenders"), err)
	} else if !info.IsDir() {
		return fmt.Errorf("required artifact %q is not a directory", filepath.Join(dist, "extenders"))
	}

	return nil
}

// validateRuntimeProfile validates the profile actually mounted into the
// runtime. Compose overrides can replace the default bind source by container
// destination, so checking the generated checkout path directly would both
// reject valid operator overrides and miss the file docker will really use.
// Start uses this as well as Deploy: container liveness must never bypass the
// credential policy merely because the runtime image already exists.
func (p *AdaptixProvider) validateRuntimeProfile(ctx context.Context) error {
	path, err := p.runtime.ServiceVolumeSource(ctx, p.name, p.cfg.LocalPath, RuntimeService, runtimeProfileTarget)
	if err != nil {
		return fmt.Errorf("resolve effective Adaptix runtime profile mount: %w", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read effective Adaptix runtime profile %q: %w", path, err)
	}
	var profile profileFile
	if err := yaml.Unmarshal(data, &profile); err != nil {
		return fmt.Errorf("parse effective Adaptix runtime profile %q: %w", path, err)
	}
	if profile.Teamserver.Interface == "" {
		return fmt.Errorf("effective Adaptix runtime profile %q does not set Teamserver.interface", path)
	}
	if profile.Teamserver.Port < 1 || profile.Teamserver.Port > 65535 {
		return fmt.Errorf("effective Adaptix runtime profile %q has invalid Teamserver.port %d", path, profile.Teamserver.Port)
	}
	return validateProfileCredentials(profile)
}

// validateProfileCredentials fails closed on the exact credentials published
// in upstream's sample profile. Adaptix normally binds on the host network,
// so shipping those defaults would expose a remotely guessable teamserver
// login rather than a merely inconvenient development default.
func validateProfileCredentials(profile profileFile) error {
	if profile.Teamserver.Password == "" && len(profile.Teamserver.Operators) == 0 {
		return fmt.Errorf("effective Adaptix runtime profile does not configure any teamserver credentials")
	}
	if profile.Teamserver.Password == "pass" {
		return fmt.Errorf("effective Adaptix runtime profile still uses upstream's default teamserver password; edit the effective profile with unique credentials and rebuild when the generated profile changed")
	}
	if profile.Teamserver.OnlyPassword && profile.Teamserver.Password == "" {
		return fmt.Errorf("effective Adaptix runtime profile enables only_password but does not set Teamserver.password")
	}
	for operator, password := range profile.Teamserver.Operators {
		if password == "" {
			return fmt.Errorf("effective Adaptix runtime profile has an empty password for operator %q", operator)
		}
		if password == "pass1" || password == "pass2" {
			return fmt.Errorf("effective Adaptix runtime profile still uses upstream's default password for operator %q; edit the effective profile with unique credentials and rebuild when the generated profile changed", operator)
		}
	}
	return nil
}

// Start starts the existing runtime project without rebuilding the server or
// extenders.
func (p *AdaptixProvider) Start(ctx context.Context) error {
	if err := p.validateComposeCheckout(); err != nil {
		return err
	}
	if err := p.validateRuntimeProfile(ctx); err != nil {
		return fmt.Errorf("refusing to start Adaptix runtime: %w", err)
	}
	if err := p.runtime.Up(ctx, p.name, p.cfg.LocalPath); err != nil {
		return fmt.Errorf("start Adaptix runtime: %w", err)
	}
	return nil
}

// Stop stops the runtime containers while keeping containers, volumes and
// checkout data for a later start.
func (p *AdaptixProvider) Stop(ctx context.Context) error {
	if err := p.validateComposeCheckout(); err != nil {
		return err
	}
	states, err := p.runtime.ProjectContainerStates(ctx, p.name)
	if err != nil {
		return fmt.Errorf("check Adaptix compose project %q: %w", p.name, err)
	}
	runtimeExists := false
	for _, state := range states {
		if state.Service == RuntimeService {
			runtimeExists = true
			break
		}
	}
	if !runtimeExists {
		return fmt.Errorf("no Adaptix runtime in compose project %q found; use --name if the instance runs under a different project name", p.name)
	}
	if err := p.runtime.Stop(ctx, p.name, p.cfg.LocalPath); err != nil {
		return fmt.Errorf("stop Adaptix runtime: %w", err)
	}
	return nil
}

// ProjectExists reports whether Docker still holds a container belonging to
// Adaptix's build or runtime service. Volumes alone are deliberately not
// ownership evidence: their project label is only a namespace, so a same-named
// project belonging to another stack must never authorize deletion.
func (p *AdaptixProvider) ProjectExists(ctx context.Context) (bool, error) {
	if err := p.validateComposeCheckout(); err != nil {
		return false, err
	}
	states, err := p.runtime.ProjectContainerStates(ctx, p.name)
	if err != nil {
		return false, fmt.Errorf("check Adaptix compose project %q: %w", p.name, err)
	}
	for _, state := range states {
		if state.Service == RuntimeService || state.Service == BuildService {
			return true, nil
		}
	}
	return false, nil
}

// Destroy tears down the whole Compose project, including named volumes
// owned by the project. Both Adaptix profiles are brought down explicitly:
// docker compose does not remove containers that belong to an inactive
// profile, so a builder left behind by an interrupted deploy would otherwise
// survive a runtime-only destroy. The source checkout and its generated
// server-dist directory are intentionally left intact: c4 manages the
// lifecycle, not the operator's Adaptix source tree.
func (p *AdaptixProvider) Destroy(ctx context.Context) error {
	if err := p.validateComposeCheckout(); err != nil {
		return err
	}
	exists, err := p.ProjectExists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("no Adaptix compose project %q found (nothing was destroyed); use --name if the instance runs under a different project name", p.name)
	}

	var downErrs []error
	if err := p.runtime.Down(ctx, p.name, p.cfg.LocalPath, true); err != nil {
		downErrs = append(downErrs, fmt.Errorf("runtime profile: %w", err))
	}
	if err := p.builder.Down(ctx, p.name, p.cfg.LocalPath, true); err != nil {
		downErrs = append(downErrs, fmt.Errorf("builder profile: %w", err))
	}
	if len(downErrs) > 0 {
		return fmt.Errorf("destroy Adaptix compose project %q: %w", p.name, errors.Join(downErrs...))
	}

	// down exits zero even when an inactive-profile container keeps the
	// project network alive, so verify the project is actually gone before
	// reporting teardown success.
	containers, err := p.runtime.ProjectContainers(ctx, p.name)
	if err != nil {
		return fmt.Errorf("verify Adaptix compose project %q teardown: %w", p.name, err)
	}
	if len(containers) > 0 {
		return fmt.Errorf("destroy Adaptix compose project %q: containers still present after teardown", p.name)
	}

	// Never delete retired volumes by label alone. Compose project labels are
	// namespaces, not proof that this checkout created the volume, and a volume
	// used only by the inactive build profile can be missing from a runtime-only
	// model. Report non-external leftovers for manual operator review instead.
	external := map[string]bool{}
	profiles := []struct {
		name    string
		compose composeControl
	}{
		{"runtime", p.runtime},
		{"builder", p.builder},
	}
	for _, profile := range profiles {
		v, err := profile.compose.ExternalVolumes(ctx, p.name, p.cfg.LocalPath)
		if err != nil {
			return fmt.Errorf("resolve %s external volumes of Adaptix compose project %q: %w", profile.name, p.name, err)
		}
		for volume := range v {
			external[volume] = true
		}
	}
	volumes, err := p.runtime.ProjectVolumes(ctx, p.name)
	if err != nil {
		return fmt.Errorf("check leftover volumes of Adaptix compose project %q: %w", p.name, err)
	}
	var remaining []string
	for _, volume := range volumes {
		if !external[volume] {
			remaining = append(remaining, volume)
		}
	}
	if len(remaining) > 0 {
		return fmt.Errorf("destroy Adaptix compose project %q: non-external volumes remain and were not removed because ownership cannot be proven: %s", p.name, strings.Join(remaining, ", "))
	}
	return nil
}

// Status inspects Docker for the runtime service. Containers are matched by
// their compose service label so one-shot build containers from an
// interrupted deploy never make the runtime look healthy.
func (p *AdaptixProvider) Status(ctx context.Context) (*LifecycleStatus, error) {
	return p.status(ctx, false)
}

// StatusWithAddress is Status plus the address declared by the profile
// actually mounted into the runtime container. It reuses the project
// inventory already fetched for status instead of listing the project again.
func (p *AdaptixProvider) StatusWithAddress(ctx context.Context) (*LifecycleStatus, error) {
	return p.status(ctx, true)
}

func (p *AdaptixProvider) status(ctx context.Context, includeAddress bool) (*LifecycleStatus, error) {
	if p.cfg.LocalPath == "" {
		return nil, fmt.Errorf("adaptix.local_path not set in config")
	}
	states, err := p.runtime.ProjectContainerStates(ctx, p.name)
	if err != nil {
		return nil, fmt.Errorf("inspect Adaptix compose project %q: %w", p.name, err)
	}

	var runtimeState *docker.ContainerState
	for i := range states {
		if states[i].Service == RuntimeService {
			runtimeState = &states[i]
			break
		}
	}
	if runtimeState == nil {
		if len(states) == 0 {
			return &LifecycleStatus{
				Deployed: false,
				Status:   provider.StatusStopped,
				Message:  "compose project not deployed",
			}, nil
		}
		return &LifecycleStatus{
			Deployed: true,
			Status:   provider.StatusStopped,
			Message:  "project exists but the runtime container is absent",
		}, nil
	}

	var status *LifecycleStatus
	state := strings.ToLower(runtimeState.State)
	if state == "running" {
		status = &LifecycleStatus{
			Deployed: true,
			Status:   provider.StatusRunning,
			Message:  fmt.Sprintf("runtime container %s is running", runtimeState.Name),
		}
	} else {
		if runtimeState.Status != "" {
			state = fmt.Sprintf("%s (%s)", runtimeState.State, runtimeState.Status)
		} else {
			state = runtimeState.State
		}
		status = &LifecycleStatus{
			Deployed: true,
			Status:   provider.StatusStopped,
			Message:  fmt.Sprintf("runtime container %s is %s", runtimeState.Name, state),
		}
	}
	if includeAddress {
		status.Address = p.runtimeAddressForContainer(ctx, runtimeState.ID)
	}
	return status, nil
}

// Health reports the lifecycle health of the runtime container. Adaptix does
// not expose a Hasura-style unauthenticated health API, so liveness here is
// container liveness rather than teamserver API authentication.
func (p *AdaptixProvider) Health(ctx context.Context) (*provider.HealthCheckResult, error) {
	status, err := p.Status(ctx)
	if err != nil {
		return nil, err
	}
	return &provider.HealthCheckResult{
		Healthy:   status.Deployed && status.Status == provider.StatusRunning,
		Message:   status.Message,
		Timestamp: time.Now(),
	}, nil
}

type profileFile struct {
	Teamserver struct {
		Interface    string            `yaml:"interface"`
		Port         int               `yaml:"port"`
		Password     string            `yaml:"password"`
		OnlyPassword bool              `yaml:"only_password"`
		Operators    map[string]string `yaml:"operators"`
	} `yaml:"Teamserver"`
}

func profileAddress(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var profile profileFile
	if err := yaml.Unmarshal(data, &profile); err != nil {
		return ""
	}
	if profile.Teamserver.Interface == "" || profile.Teamserver.Port == 0 {
		return ""
	}
	return net.JoinHostPort(profile.Teamserver.Interface, strconv.Itoa(profile.Teamserver.Port))
}

// Address returns the teamserver bind address declared by the checkout's
// generated server-dist profile, falling back to the source profile. It cannot
// inspect Docker because the provider interface has no context; CLI lifecycle
// output uses RuntimeAddress so Compose overrides are reflected. An empty
// string means no readable profile declares a port.
func (p *AdaptixProvider) Address() string {
	if p.cfg.LocalPath == "" {
		return ""
	}
	paths := []string{
		filepath.Join(p.cfg.LocalPath, "AdaptixServer", "server-dist", "profile.yaml"),
		filepath.Join(p.cfg.LocalPath, "AdaptixServer", "profile.yaml"),
	}
	for _, path := range paths {
		if address := profileAddress(path); address != "" {
			return address
		}
	}
	return ""
}

func (p *AdaptixProvider) runtimeAddressForContainer(ctx context.Context, containerID string) string {
	path, err := p.runtime.ContainerMountSource(ctx, containerID, runtimeProfileTarget)
	if err != nil {
		return ""
	}
	return profileAddress(path)
}

// RuntimeAddress resolves the address from the profile actually mounted into
// the runtime service. It returns empty rather than falling back to the
// generated default when that effective mount cannot be resolved, because a
// fallback would display coordinates for a profile Adaptix is not using.
func (p *AdaptixProvider) RuntimeAddress(ctx context.Context) string {
	states, err := p.runtime.ProjectContainerStates(ctx, p.name)
	if err != nil {
		return ""
	}
	for _, state := range states {
		if state.Service != RuntimeService {
			continue
		}
		return p.runtimeAddressForContainer(ctx, state.ID)
	}
	return ""
}

// Listeners is not implemented because c4 does not yet use the Adaptix
// teamserver API; this provider is lifecycle-only.
func (p *AdaptixProvider) Listeners(_ context.Context) ([]provider.Listener, error) {
	return []provider.Listener{}, fmt.Errorf("listeners not supported for Adaptix yet")
}

// StartListener is not implemented for the lifecycle-only Adaptix provider.
func (p *AdaptixProvider) StartListener(_ context.Context, _ provider.Listener) (*provider.Listener, error) {
	return nil, fmt.Errorf("start-listener not supported for Adaptix yet")
}

// StopListener is not implemented for the lifecycle-only Adaptix provider.
func (p *AdaptixProvider) StopListener(_ context.Context, _ string) error {
	return fmt.Errorf("stop-listener not supported for Adaptix yet")
}

// Callbacks is not implemented for the lifecycle-only Adaptix provider.
func (p *AdaptixProvider) Callbacks(_ context.Context) ([]provider.Callback, error) {
	return []provider.Callback{}, fmt.Errorf("callbacks not supported for Adaptix yet")
}

// Payloads is not implemented for the lifecycle-only Adaptix provider.
func (p *AdaptixProvider) Payloads(_ context.Context) ([]provider.Payload, error) {
	return []provider.Payload{}, fmt.Errorf("payloads not supported for Adaptix yet")
}

// GeneratePayload is not implemented for the lifecycle-only Adaptix provider.
func (p *AdaptixProvider) GeneratePayload(_ context.Context, _ map[string]any) (*provider.Payload, error) {
	return nil, fmt.Errorf("generate-payload not supported for Adaptix yet")
}

// Ensure AdaptixProvider implements provider.Provider.
var _ provider.Provider = (*AdaptixProvider)(nil)
