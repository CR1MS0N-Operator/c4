package cmd

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/execprovider"
	"github.com/CR1MS0N-Operator/c4/pkg/mythic"
	"github.com/CR1MS0N-Operator/c4/pkg/output"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
	"github.com/CR1MS0N-Operator/c4/pkg/sliver"
	"github.com/spf13/cobra"
)

type healthStatus struct {
	name    string
	c2Type  string
	status  string
	host    string
	version string
	message string
}

func printHealthStatus(h healthStatus) {
	fmt.Printf("%-16s %-10s %-12s %-22s %-10s\n", sanitizeField(h.name), sanitizeField(h.c2Type), sanitizeField(h.status), sanitizeField(h.host), sanitizeField(h.version))
	if h.message != "" {
		fmt.Printf("  └─ %s\n", sanitizeField(h.message))
	}
}

func statusToOutput(h healthStatus) output.InstanceStatus {
	kind := "native"
	var caps []string
	switch h.c2Type {
	case "Mythic":
		caps = []string{"lifecycle", "status", "listeners", "callbacks", "payloads"}
	case "Adaptix", "Sliver":
		caps = []string{"lifecycle", "status"}
	case "Exec":
		kind = "exec"
		caps = []string{"lifecycle", "status"}
	default:
		kind = "unconfigured"
		caps = make([]string, 0)
	}
	return output.InstanceStatus{
		Name:         output.Sanitize(h.name),
		Type:         output.Sanitize(h.c2Type),
		Status:       output.Sanitize(h.status),
		Host:         output.Sanitize(h.host),
		Version:      output.Sanitize(h.version),
		Message:      output.Sanitize(h.message),
		ProviderKind: kind,
		Capabilities: caps,
	}
}

// runHealthChecks executes independent provider checks concurrently while
// preserving their configured order in the returned rows.
func runHealthChecks(checks []func() healthStatus) []healthStatus {
	rows := make([]healthStatus, len(checks))
	var wg sync.WaitGroup
	wg.Add(len(checks))
	for i, check := range checks {
		go func() {
			defer wg.Done()
			rows[i] = check()
		}()
	}
	wg.Wait()
	return rows
}

// loadExecProviders scans the active providers directory (*.yaml) and returns a list of providers.
func loadExecProviders() ([]*execprovider.Provider, error) {
	dir, err := providersDir()
	if err != nil {
		return nil, err
	}
	if _, statErr := os.Stat(dir); statErr == nil {
		if err := config.EnsurePrivateDir(dir); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(statErr) {
		return nil, fmt.Errorf("inspect exec provider directory %q: %w", dir, statErr)
	}
	configs, err := execprovider.LoadDir(dir)
	var providers []*execprovider.Provider
	for _, cfg := range configs {
		providers = append(providers, execprovider.New(cfg))
	}
	return providers, err
}

// statusCmd shows the status of C2 instances.
var statusCmd = &cobra.Command{
	Use:   "status [c2]",
	Short: "Show C2 instance status",
	Long:  `Display the status of all configured C2 instances, or a specific one if provided. Use --exec when a wrapper name collides with a native provider.`,
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if rootConfig == nil {
			return fmt.Errorf("config not loaded")
		}

		targetC2 := ""
		if len(args) == 1 {
			targetC2 = args[0]
		}
		nameFlag, _ := cmd.Flags().GetString("name")
		forceExec, _ := cmd.Flags().GetBool("exec")

		rootLogger.Debug().Str("config_host", rootConfig.Mythic.Host).Int("config_port", rootConfig.Mythic.APIPort).Bool("config_ssl", rootConfig.Mythic.SSL).Msg("status check")

		checks := make([]func() healthStatus, 0)
		if !forceExec && (targetC2 == "" || targetC2 == "mythic") {
			checks = append(checks, func() healthStatus {
				return collectMythicStatus(mythicProject(nameFlag, "mythic"), nameFlag != "")
			})
		}

		// Adaptix
		if !forceExec && (targetC2 == "" || targetC2 == "adaptix") {
			name := instanceProject(nameFlag, "adaptix")
			checks = append(checks, func() healthStatus { return collectAdaptixStatus(name) })
		}

		// Sliver
		if !forceExec && (targetC2 == "" || targetC2 == sliver.DefaultName) {
			checks = append(checks, func() healthStatus { return collectSliverStatus(nameFlag) })
		}

		// Exec providers from active providers directory
		var warnings []string
		execProviders, err := loadExecProviders()
		if err != nil {
			rootLogger.Warn().Err(err).Msg("failed to load exec providers")
			warnings = append(warnings, fmt.Sprintf("failed to load exec providers: %v", err))
		}
		for _, ep := range execProviders {
			if targetC2 != "" && targetC2 != ep.Name() {
				continue
			}
			// Native provider names are reserved unless --exec explicitly asks
			// for the wrapper; otherwise their YAML rows duplicate native rows.
			if !forceExec && (ep.Name() == "mythic" || ep.Name() == "adaptix" || ep.Name() == sliver.DefaultName) {
				continue
			}
			ep := ep
			checks = append(checks, func() healthStatus { return collectExecStatus(ep) })
		}

		rows := runHealthChecks(checks)
		if !forceExec && targetC2 == "havoc" {
			rows = append(rows, healthStatus{name: "havoc", c2Type: "Havoc", status: "Not configured"})
		}

		if isJSONOutput() {
			items := make([]output.InstanceStatus, 0, len(rows))
			for _, row := range rows {
				items = append(items, statusToOutput(row))
			}
			return output.WriteJSON(os.Stdout, "status", items, warnings...)
		}

		fmt.Printf("%-16s %-10s %-12s %-22s %-10s\n", "NAME", "TYPE", "STATUS", "HOST", "VERSION")
		fmt.Println(string(rune(0x2500)) + "────────────────────────────────────────────────────────────────────────────")
		for _, row := range rows {
			printHealthStatus(row)
		}

		return nil
	},
}

type mythicStatusProbe interface {
	Status(ctx context.Context) (*mythic.LifecycleStatus, error)
	Connect(ctx context.Context) error
	Health(ctx context.Context) (*provider.HealthCheckResult, error)
	Disconnect(ctx context.Context) error
}

func collectMythicStatus(name string, explicitName bool) healthStatus {
	cfg := rootConfig.Mythic
	p, err := configuredMythicProvider(name)
	if err != nil {
		return healthStatus{name: name, c2Type: "Mythic", status: "Error", message: err.Error()}
	}

	host := fmt.Sprintf("%s:%d", cfg.Host, cfg.APIPort)
	version := cfg.Version
	if version == "" {
		version = "latest"
	}
	status, message := assessMythicStatus(cfg, explicitName, p, 15*time.Second, 15*time.Second)
	return healthStatus{name: name, c2Type: "Mythic", status: status, host: host, version: version, message: message}
}

// assessMythicStatus combines two independent probes: Docker Compose describes
// the selected local project, while GraphQL describes only the configured
// endpoint. The endpoint probe gets its own timeout so a slow or unavailable
// Docker daemon cannot consume its budget, and endpoint health never proves
// that an explicitly named Compose project exists.
func assessMythicStatus(cfg config.C2Config, explicitName bool, p mythicStatusProbe, lifecycleTimeout, apiTimeout time.Duration) (status, message string) {
	lifecycleCtx, lifecycleCancel := context.WithTimeout(context.Background(), lifecycleTimeout)
	lifecycle, lifecycleErr := p.Status(lifecycleCtx)
	lifecycleCancel()

	composeNote := ""
	if lifecycleErr != nil {
		composeNote = fmt.Sprintf("compose status unknown: %s", lifecycleErr.Error())
	} else {
		if state, note, terminal := mythicLifecyclePresentation(lifecycle); terminal {
			return state, note
		}
		composeNote = mythicComposeNote(lifecycle)
	}

	apiNote := "hasura_secret not configured"
	apiHealthy := false
	apiUnreachable := false
	apiError := false
	apiUnhealthy := false
	if cfg.HasuraSecret != "" {
		apiCtx, apiCancel := context.WithTimeout(context.Background(), apiTimeout)
		defer apiCancel()
		if err := p.Connect(apiCtx); err != nil {
			apiUnreachable = true
			apiNote = err.Error()
		} else {
			defer p.Disconnect(context.Background())
			health, err := p.Health(apiCtx)
			if err != nil {
				apiError = true
				apiNote = err.Error()
			} else {
				apiHealthy = health.Healthy
				apiUnhealthy = !health.Healthy
				apiNote = health.Message
			}
		}
	}
	message = composeNote + "; endpoint: " + apiNote

	if lifecycleErr != nil {
		switch {
		case apiHealthy && !explicitName:
			return "Running", message
		case apiUnreachable:
			return "Unreachable", message
		case apiError:
			return "Error", message
		case apiUnhealthy:
			return "Unhealthy", message
		default:
			return "Unknown", message
		}
	}

	if explicitName && lifecycle.State == mythic.LifecycleNotDeployed {
		return "Not deployed", message
	}
	if cfg.HasuraSecret == "" {
		if lifecycle.State == mythic.LifecycleNotDeployed {
			return "Not deployed", message
		}
		return "Running", message
	}
	if apiUnreachable {
		return "Unreachable", message
	}
	if apiError {
		return "Error", message
	}
	if apiHealthy {
		return "Running", message
	}
	return "Unhealthy", message
}

// mythicLifecyclePresentation maps a compose lifecycle state onto the status
// row. Stopped and degraded states are terminal because API health cannot
// make a partially stopped deployment healthy; running and absent states fall
// through to the GraphQL health check.
func mythicLifecyclePresentation(lifecycle *mythic.LifecycleStatus) (state, message string, terminal bool) {
	switch lifecycle.State {
	case mythic.LifecycleStopped:
		message := fmt.Sprintf("0/%d containers running", lifecycle.Containers)
		if lifecycle.Containers == 0 {
			message = fmt.Sprintf("no containers; %d compose volumes remain", lifecycle.Volumes)
		}
		return "Stopped", message, true
	case mythic.LifecycleDegraded:
		return "Degraded", fmt.Sprintf("%d/%d containers running", lifecycle.Running, lifecycle.Containers), true
	}
	return "", "", false
}

func mythicComposeNote(lifecycle *mythic.LifecycleStatus) string {
	if lifecycle.State == mythic.LifecycleNotDeployed {
		return "no local Compose project"
	}
	return fmt.Sprintf("%d/%d containers running", lifecycle.Running, lifecycle.Containers)
}

func collectSliverStatus(nameFlag string) healthStatus {
	displayName := mythicProject(nameFlag, sliver.DefaultName)
	p, err := sliverProvider(nameFlag)
	if err != nil {
		return healthStatus{name: displayName, c2Type: "Sliver", status: "No config", message: err.Error()}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	health, err := p.Health(ctx)
	if err != nil {
		return healthStatus{name: p.Name(), c2Type: "Sliver", status: "Error", host: p.Endpoint(), message: err.Error()}
	}
	if health.Healthy {
		return healthStatus{name: p.Name(), c2Type: "Sliver", status: "Running", host: p.Endpoint(), message: health.Message}
	}
	status := "Stopped"
	if _, state, stateErr := p.TrackedState(); stateErr == nil && state == "live" {
		status = "Unhealthy"
	}
	return healthStatus{name: p.Name(), c2Type: "Sliver", status: status, host: p.Endpoint(), message: health.Message}
}

func collectExecStatus(p *execprovider.Provider) healthStatus {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	name := p.Name()

	if err := p.Connect(ctx); err != nil {
		return healthStatus{name: name, c2Type: "Exec", status: "No config", message: err.Error()}
	}

	health, err := p.Health(ctx)
	if err != nil {
		return healthStatus{name: name, c2Type: "Exec", status: "Error", message: err.Error()}
	}

	status := "Stopped"
	if health.Healthy {
		status = "Running"
	}
	return healthStatus{name: name, c2Type: "Exec", status: status, message: health.Message}
}

func init() {
	statusCmd.Flags().String("name", "", "instance name for lifecycle providers (defaults to c2 name)")
	statusCmd.Flags().Bool("exec", false, "select an exec provider even when its name collides with a native provider")
}
