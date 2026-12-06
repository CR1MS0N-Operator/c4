package cmd

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/execprovider"
	"github.com/CR1MS0N-Operator/c4/pkg/mythic"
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

// loadExecProviders scans ~/.c4/providers/*.yaml and returns a list of providers.
func loadExecProviders() ([]*execprovider.Provider, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := home + "/.c4/providers"
	configs, err := execprovider.LoadDir(dir)
	if err != nil {
		return nil, err
	}
	var providers []*execprovider.Provider
	for _, cfg := range configs {
		providers = append(providers, execprovider.New(cfg))
	}
	return providers, nil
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

		fmt.Printf("%-16s %-10s %-12s %-22s %-10s\n", "NAME", "TYPE", "STATUS", "HOST", "VERSION")
		fmt.Println(string(rune(0x2500)) + "────────────────────────────────────────────────────────────────────────────")

		checks := make([]func() healthStatus, 0)
		if !forceExec && (targetC2 == "" || targetC2 == "mythic") {
			checks = append(checks, collectMythicStatus)
		}

		// Adaptix
		if !forceExec && (targetC2 == "" || targetC2 == "adaptix") {
			name := instanceProject(nameFlag, "adaptix")
			checks = append(checks, func() healthStatus { return collectAdaptixStatus(name) })
		}

		// Exec providers from ~/.c4/providers/*.yaml
		execProviders, err := loadExecProviders()
		if err != nil {
			rootLogger.Warn().Err(err).Msg("failed to load exec providers")
		}
		for _, ep := range execProviders {
			if targetC2 != "" && targetC2 != ep.Name() {
				continue
			}
			checks = append(checks, func() healthStatus { return collectExecStatus(ep) })
		}

		for _, row := range runHealthChecks(checks) {
			printHealthStatus(row)
		}

		if !forceExec && targetC2 == "sliver" {
			fmt.Printf("%-16s %-10s %-12s %-22s %-10s\n", "sliver", "Sliver", "Not configured", "", "")
		}
		if !forceExec && targetC2 == "havoc" {
			fmt.Printf("%-16s %-10s %-12s %-22s %-10s\n", "havoc", "Havoc", "Not configured", "", "")
		}

		return nil
	},
}

func collectMythicStatus() healthStatus {
	cfg := rootConfig.Mythic
	p := mythic.NewMythicProvider("mythic", cfg)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	host := fmt.Sprintf("%s:%d", cfg.Host, cfg.APIPort)
	version := cfg.Version
	if version == "" {
		version = "latest"
	}

	if cfg.HasuraSecret == "" {
		return healthStatus{name: "mythic", c2Type: "Mythic", status: "No secret", host: host, version: version, message: "hasura_secret not configured"}
	}

	if err := p.Connect(ctx); err != nil {
		return healthStatus{name: "mythic", c2Type: "Mythic", status: "Unreachable", host: host, version: version, message: err.Error()}
	}
	defer p.Disconnect(context.Background())

	health, err := p.Health(ctx)
	if err != nil {
		return healthStatus{name: "mythic", c2Type: "Mythic", status: "Error", host: host, version: version, message: err.Error()}
	}

	status := "Unhealthy"
	if health.Healthy {
		status = "Running"
	}
	return healthStatus{name: "mythic", c2Type: "Mythic", status: status, host: host, version: version, message: health.Message}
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
	statusCmd.Flags().String("name", "", "Compose instance name for lifecycle providers (defaults to c2 name)")
	statusCmd.Flags().Bool("exec", false, "select an exec provider even when its name collides with a native provider")
}
