// Package mythic implements the Mythic C2 provider interface.
package mythic

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/docker"
	"github.com/CR1MS0N-Operator/c4/pkg/graphql"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
)

// MythicProvider implements the provider.Provider interface for Mythic.
type MythicProvider struct {
	name         string
	cfg          config.C2Config
	client       *graphql.Client
	docker       *docker.ComposeManager
	connectProbe atomic.Pointer[provider.HealthCheckResult]
}

// NewMythicProvider creates a new Mythic provider instance.
func NewMythicProvider(name string, cfg config.C2Config) *MythicProvider {
	return &MythicProvider{name: name, cfg: cfg}
}

// NewMythicProviderWithDocker creates a Mythic provider whose lifecycle
// operations (Destroy) shell out to docker compose through the given socket.
func NewMythicProviderWithDocker(name string, cfg config.C2Config, socket string) *MythicProvider {
	return &MythicProvider{name: name, cfg: cfg, docker: docker.NewComposeManager(socket, "")}
}

// Type returns the provider type.
func (p *MythicProvider) Type() provider.Type {
	return provider.TypeMythic
}

// Name returns the provider instance name.
func (p *MythicProvider) Name() string {
	return p.name
}

// endpoint returns the GraphQL URL for the given config and port.
func endpoint(cfg config.C2Config, port int) string {
	scheme := "http"
	if cfg.SSL {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s/graphql/", scheme, net.JoinHostPort(cfg.Host, strconv.Itoa(port)))
}

// Connect establishes a connection to the Mythic server.
// For Mythic v3 (Hasura-backed), it uses the x-hasura-admin-secret for auth.
// The successful connectivity probe is retained for the first Health call so
// status does not immediately repeat the same operator query.
func (p *MythicProvider) Connect(ctx context.Context) error {
	switch {
	case !p.cfg.SSL && !isLoopback(p.cfg.Host):
		p.warnf("ssl is disabled; the Hasura admin secret is sent to %s in clear text", p.cfg.Host)
	case p.cfg.SSL && p.cfg.InsecureSkipVerify:
		p.warnf("TLS certificate verification is disabled (insecure_skip_verify); the Hasura admin secret can be intercepted")
	}

	ep := endpoint(p.cfg, p.cfg.APIPort)

	// Try primary endpoint first (nginx on api_port)
	client, probe, err := p.tryConnect(ctx, ep)
	if err == nil {
		p.client = client
		p.connectProbe.Store(probe)
		return nil
	}

	// The direct backend on server_port is only tried when explicitly enabled,
	// and with the same scheme and TLS settings as the primary.
	if p.cfg.ServerPortFallback && p.cfg.ServerPort > 0 && p.cfg.ServerPort != p.cfg.APIPort {
		fallbackEp := endpoint(p.cfg, p.cfg.ServerPort)
		p.warnf("primary endpoint %s failed (%v); falling back to %s (server_port_fallback)", ep, err, fallbackEp)
		fallbackClient, fallbackProbe, fbErr := p.tryConnect(ctx, fallbackEp)
		if fbErr == nil {
			p.client = fallbackClient
			p.connectProbe.Store(fallbackProbe)
			return nil
		}
		return fmt.Errorf("primary (%s): %w; fallback (%s): %w", ep, err, fallbackEp, fbErr)
	}

	return fmt.Errorf("connect to %s: %w", ep, err)
}

func (p *MythicProvider) warnf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "warning: mythic: "+format+"\n", args...)
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// tryConnect attempts to create a client and verify connectivity.
func (p *MythicProvider) tryConnect(ctx context.Context, endpoint string) (*graphql.Client, *provider.HealthCheckResult, error) {
	timeout := 10 * time.Second
	client, err := graphql.NewClient(endpoint, p.cfg.HasuraSecret, graphql.TLSOptions{
		CAFile:             p.cfg.CAFile,
		CertFingerprint:    p.cfg.CertFingerprint,
		InsecureSkipVerify: p.cfg.InsecureSkipVerify,
	}, timeout)
	if err != nil {
		return nil, nil, err
	}

	// Verify connectivity with a simple query
	var resp meResponse
	if err := client.Do(ctx, `{ operator { id username current_operation_id } }`, nil, &resp); err != nil {
		return nil, nil, err
	}
	if len(resp.Data.Operator) == 0 {
		return nil, nil, fmt.Errorf("authenticated but no operators found")
	}
	return client, operatorHealth(resp.Data.Operator[0]), nil
}

// Disconnect closes the connection to the Mythic server.
func (p *MythicProvider) Disconnect(_ context.Context) error {
	p.client = nil
	p.connectProbe.Store(nil)
	return nil
}

// Deploy deploys the Mythic instance via Docker Compose.
func (p *MythicProvider) Deploy(_ context.Context) error {
	return fmt.Errorf("not yet implemented")
}

// Destroy tears down the Mythic Compose project (containers, networks and
// named volumes) for this provider's instance name.
func (p *MythicProvider) Destroy(ctx context.Context) error {
	if p.cfg.LocalPath == "" {
		return fmt.Errorf("mythic.local_path not set in config")
	}
	dm := p.docker
	if dm == nil {
		dm = docker.NewComposeManager("", "")
	}
	// docker compose exits zero even when the project does not exist, so
	// verify there is something to destroy instead of a silent no-op.
	containers, err := dm.ProjectContainers(ctx, p.name)
	if err != nil {
		return fmt.Errorf("check mythic compose project %q: %w", p.name, err)
	}
	volumes, err := dm.ProjectVolumes(ctx, p.name)
	if err != nil {
		return fmt.Errorf("check mythic compose project %q volumes: %w", p.name, err)
	}
	if len(containers) == 0 && len(volumes) == 0 {
		return fmt.Errorf("no compose project %q found (nothing was destroyed)", p.name)
	}
	if err := dm.Down(ctx, p.name, p.cfg.LocalPath, true); err != nil {
		return fmt.Errorf("destroy mythic compose project %q: %w", p.name, err)
	}
	// down -v removes only volumes declared in the current compose file;
	// retired volumes still carrying the project label are removed
	// explicitly — except volumes the effective compose model declares
	// external, which survive teardown by design — and anything left behind
	// is a teardown failure, not a quiet success.
	remaining, err := dm.RemoveRetiredVolumes(ctx, p.name, p.cfg.LocalPath)
	if err != nil {
		return fmt.Errorf("clean up leftover volumes of mythic compose project %q: %w", p.name, err)
	}
	if len(remaining) > 0 {
		return fmt.Errorf("destroy mythic compose project %q: volumes still present after teardown: %s", p.name, strings.Join(remaining, ", "))
	}
	return nil
}

type mythicOperator struct {
	ID                 int    `json:"id"`
	Username           string `json:"username"`
	CurrentOperationID int    `json:"current_operation_id"`
}

// meResponse is used to unmarshal the operator health-check query.
type meResponse struct {
	Data struct {
		Operator []mythicOperator `json:"operator"`
	} `json:"data"`
}

func operatorHealth(op mythicOperator) *provider.HealthCheckResult {
	return &provider.HealthCheckResult{
		Healthy:   true,
		Message:   fmt.Sprintf("connected as %s (operation %d)", op.Username, op.CurrentOperationID),
		Timestamp: time.Now(),
	}
}

// connectProbeFreshness bounds how long a successful connection probe can
// stand in for the first health check. It exists for the immediate
// Connect-then-Health CLI flow, not as a long-lived health cache.
const connectProbeFreshness = time.Second

// Health checks whether the Mythic server is reachable and healthy.
// Returns a HealthCheckResult with operator info on success. The first call
// immediately after a successful Connect reports that connection probe instead
// of issuing the identical query again; later or delayed calls query the server
// normally.
func (p *MythicProvider) Health(ctx context.Context) (*provider.HealthCheckResult, error) {
	if p.client == nil {
		return &provider.HealthCheckResult{
			Healthy:   false,
			Message:   "not connected — call Connect first",
			Timestamp: time.Now(),
		}, nil
	}

	if stored := p.connectProbe.Swap(nil); stored != nil {
		probe := *stored
		if time.Since(probe.Timestamp) <= connectProbeFreshness {
			return &probe, nil
		}
	}

	var resp meResponse
	if err := p.client.Do(ctx, `{ operator { id username current_operation_id } }`, nil, &resp); err != nil {
		return &provider.HealthCheckResult{
			Healthy:   false,
			Message:   fmt.Sprintf("health check failed: %s", err.Error()),
			Timestamp: time.Now(),
		}, nil
	}

	if len(resp.Data.Operator) == 0 {
		return &provider.HealthCheckResult{
			Healthy:   false,
			Message:   "authenticated but no operators found",
			Timestamp: time.Now(),
		}, nil
	}

	return operatorHealth(resp.Data.Operator[0]), nil
}

type c2profileResponse struct {
	Data struct {
		C2Profiles []c2profile `json:"c2profile"`
	} `json:"data"`
}

type c2profile struct {
	ID               int    `json:"id"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	Running          bool   `json:"running"`
	ContainerRunning bool   `json:"container_running"`
	Deleted          bool   `json:"deleted"`
	Semver           string `json:"semver"`
}

// Listeners returns all non-deleted C2 profiles from Mythic.
func (p *MythicProvider) Listeners(ctx context.Context) ([]provider.Listener, error) {
	if p.client == nil {
		return []provider.Listener{}, fmt.Errorf("not connected — call Connect first")
	}

	var resp c2profileResponse
	if err := p.client.Do(ctx, `{ c2profile(where: {deleted: {_eq: false}}) { id name running container_running description semver } }`, nil, &resp); err != nil {
		return []provider.Listener{}, fmt.Errorf("list listeners: %w", err)
	}

	listeners := make([]provider.Listener, 0, len(resp.Data.C2Profiles))
	for _, cp := range resp.Data.C2Profiles {
		status := provider.StatusStopped
		if cp.Running {
			status = provider.StatusRunning
		}
		listeners = append(listeners, provider.Listener{
			ID:       strconv.Itoa(cp.ID),
			Name:     cp.Name,
			Type:     cp.Semver,
			Host:     p.cfg.Host,
			Port:     p.cfg.APIPort,
			Status:   status,
			Provider: provider.TypeMythic,
		})
	}

	return listeners, nil
}

// StartListener starts a C2 profile by name (upsert: if exists, start; if new, create).
func (p *MythicProvider) StartListener(ctx context.Context, l provider.Listener) (*provider.Listener, error) {
	if p.client == nil {
		return nil, fmt.Errorf("not connected — call Connect first")
	}

	// Look up existing profile by name
	var lookup struct {
		Data struct {
			C2Profiles []c2profile `json:"c2profile"`
		} `json:"data"`
	}
	if err := p.client.Do(ctx, `query($name: String!) { c2profile(where: {name: {_eq: $name}}) { id name running } }`, map[string]any{"name": l.Name}, &lookup); err != nil {
		return nil, fmt.Errorf("lookup listener %q: %w", l.Name, err)
	}

	var updated c2profile

	if len(lookup.Data.C2Profiles) > 0 {
		existing := lookup.Data.C2Profiles[0]
		// Update existing — set running = true
		var updResp struct {
			Data struct {
				Result c2profile `json:"update_c2profile_by_pk"`
			} `json:"data"`
		}
		if err := p.client.Do(ctx, fmt.Sprintf(`mutation { update_c2profile_by_pk(pk_columns: {id: %d}, _set: {running: true}) { id name running } }`, existing.ID), nil, &updResp); err != nil {
			return nil, fmt.Errorf("start listener %q: %w", l.Name, err)
		}
		updated = updResp.Data.Result
	} else {
		// Create new profile
		desc := l.Name
		if l.Name != "" {
			desc = fmt.Sprintf("Managed by C4 — %s", l.Name)
		}
		var insResp struct {
			Data struct {
				Result c2profile `json:"insert_c2profile_one"`
			} `json:"data"`
		}
		vars := map[string]any{"name": l.Name, "description": desc}
		if err := p.client.Do(ctx, `mutation($name: String!, $description: String!) { insert_c2profile_one(object: {name: $name, description: $description}) { id name running } }`, vars, &insResp); err != nil {
			return nil, fmt.Errorf("create listener %q: %w", l.Name, err)
		}
		updated = insResp.Data.Result
	}

	return &provider.Listener{
		ID:       strconv.Itoa(updated.ID),
		Name:     updated.Name,
		Type:     "Mythic",
		Host:     p.cfg.Host,
		Port:     p.cfg.APIPort,
		Status:   provider.StatusRunning,
		Provider: provider.TypeMythic,
	}, nil
}

// StopListener stops a Mythic C2 profile by ID.
func (p *MythicProvider) StopListener(ctx context.Context, id string) error {
	if p.client == nil {
		return fmt.Errorf("not connected — call Connect first")
	}

	intID, err := strconv.Atoi(id)
	if err != nil {
		return fmt.Errorf("invalid listener id %q: %w", id, err)
	}

	var resp struct {
		Data struct {
			Result c2profile `json:"update_c2profile_by_pk"`
		} `json:"data"`
	}
	if err := p.client.Do(ctx, fmt.Sprintf(`mutation { update_c2profile_by_pk(pk_columns: {id: %d}, _set: {running: false}) { id name running } }`, intID), nil, &resp); err != nil {
		return fmt.Errorf("stop listener %s: %w", id, err)
	}

	if resp.Data.Result.ID == 0 {
		return fmt.Errorf("listener %s not found", id)
	}

	return nil
}

// callbackResponse is used to unmarshal the callback query.
type callbackResponse struct {
	Data struct {
		Callbacks []mythicCallback `json:"callback"`
	} `json:"data"`
}

type mythicCallback struct {
	ID           int    `json:"id"`
	DisplayID    int    `json:"display_id"`
	IP           string `json:"ip"`
	Host         string `json:"host"`
	User         string `json:"user"`
	ProcessName  string `json:"process_name"`
	PID          int    `json:"pid"`
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	LastCheckin  string `json:"last_checkin"`
	SleepInfo    string `json:"sleep_info"`
	Description  string `json:"description"`
	Domain       string `json:"domain"`
}

// payloadResponse is used to unmarshal the payload query.
type payloadResponse struct {
	Data struct {
		Payloads []mythicPayload `json:"payload"`
	} `json:"data"`
}

type mythicPayload struct {
	ID                int    `json:"id"`
	UUID              string `json:"uuid"`
	Description       string `json:"description"`
	AutoGen           bool   `json:"auto_generated"`
	BuildPhase        string `json:"build_phase"`
	PayloadTypeSemver string `json:"payload_type_semver"`
	OS                string `json:"os"`
	CreationTime      string `json:"creation_time"`
}

// Callbacks returns active callbacks from Mythic.
func (p *MythicProvider) Callbacks(ctx context.Context) ([]provider.Callback, error) {
	if p.client == nil {
		return []provider.Callback{}, fmt.Errorf("not connected — call Connect first")
	}

	var resp callbackResponse
	if err := p.client.Do(ctx, `{ callback(where: {active: {_eq: true}}, order_by: {last_checkin: desc}) { id display_id ip host user process_name pid os architecture last_checkin sleep_info description domain } }`, nil, &resp); err != nil {
		return []provider.Callback{}, fmt.Errorf("list callbacks: %w", err)
	}

	callbacks := make([]provider.Callback, 0, len(resp.Data.Callbacks))
	for _, c := range resp.Data.Callbacks {
		callbacks = append(callbacks, provider.Callback{
			ID:       strconv.Itoa(c.ID),
			Listener: c.Description,
			Agent:    fmt.Sprintf("%s/%s", c.OS, c.Architecture),
			Host:     c.Host,
			User:     c.User,
			PID:      c.PID,
			Status:   provider.StatusRunning,
		})
	}

	return callbacks, nil
}

// Payloads returns payloads known to Mythic.
func (p *MythicProvider) Payloads(ctx context.Context) ([]provider.Payload, error) {
	if p.client == nil {
		return []provider.Payload{}, fmt.Errorf("not connected — call Connect first")
	}

	var resp payloadResponse
	if err := p.client.Do(ctx, `{ payload { id uuid description auto_generated build_phase payload_type_semver os creation_time } }`, nil, &resp); err != nil {
		return []provider.Payload{}, fmt.Errorf("list payloads: %w", err)
	}

	payloads := make([]provider.Payload, 0, len(resp.Data.Payloads))
	for _, p2 := range resp.Data.Payloads {
		payloads = append(payloads, provider.Payload{
			ID:       strconv.Itoa(p2.ID),
			Name:     p2.Description,
			Type:     p2.PayloadTypeSemver,
			Format:   p2.BuildPhase,
			FilePath: p2.UUID,
		})
	}

	return payloads, nil
}
