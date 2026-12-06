package cmd

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/execprovider"
	"github.com/CR1MS0N-Operator/c4/pkg/mythic"
	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
)

func printHealthTable(log zerolog.Logger, name, c2Type, status, host, version, message string) {
	fmt.Printf("%-16s %-10s %-12s %-22s %-10s\n", sanitizeField(name), sanitizeField(c2Type), sanitizeField(status), sanitizeField(host), sanitizeField(version))
	if message != "" {
		fmt.Printf("  └─ %s\n", sanitizeField(message))
	}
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
	Long:  `Display the status of all configured C2 instances, or a specific one if provided.`,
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

		rootLogger.Debug().Str("config_host", rootConfig.Mythic.Host).Int("config_port", rootConfig.Mythic.APIPort).Bool("config_ssl", rootConfig.Mythic.SSL).Msg("status check")

		fmt.Printf("%-16s %-10s %-12s %-22s %-10s\n", "NAME", "TYPE", "STATUS", "HOST", "VERSION")
		fmt.Println(string(rune(0x2500)) + "────────────────────────────────────────────────────────────────────────────")

		// Mythic
		if targetC2 == "" || targetC2 == "mythic" {
			displayMythicStatus(mythicProject(nameFlag, "mythic"))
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
			displayExecStatus(ep)
		}

		if targetC2 == "sliver" {
			fmt.Printf("%-16s %-10s %-12s %-22s %-10s\n", "sliver", "Sliver", "Not configured", "", "")
		}
		if targetC2 == "havoc" {
			fmt.Printf("%-16s %-10s %-12s %-22s %-10s\n", "havoc", "Havoc", "Not configured", "", "")
		}

		return nil
	},
}

func init() {
	statusCmd.Flags().String("name", "", "Mythic instance name (defaults to c2 name)")
}

func displayMythicStatus(name string) {
	cfg := rootConfig.Mythic
	p, err := configuredMythicProvider(name)
	if err != nil {
		printHealthTable(rootLogger, name, "Mythic", "Error", "", "", err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	host := fmt.Sprintf("%s:%d", cfg.Host, cfg.APIPort)
	version := cfg.Version
	if version == "" {
		version = "latest"
	}

	lifecycle, err := p.Status(ctx)
	if err != nil {
		printHealthTable(rootLogger, name, "Mythic", "Error", host, version, err.Error())
		return
	}

	if state, message, terminal := mythicLifecyclePresentation(lifecycle); terminal {
		printHealthTable(rootLogger, name, "Mythic", state, host, version, message)
		return
	}

	composeNote := mythicComposeNote(lifecycle)

	if cfg.HasuraSecret == "" {
		status := "Running"
		if lifecycle.State == mythic.LifecycleNotDeployed {
			status = "Not deployed"
		}
		printHealthTable(rootLogger, name, "Mythic", status, host, version,
			composeNote+"; hasura_secret not configured")
		return
	}

	if err := p.Connect(ctx); err != nil {
		printHealthTable(rootLogger, name, "Mythic", "Unreachable", host, version,
			fmt.Sprintf("%s; %s", composeNote, err.Error()))
		return
	}
	defer p.Disconnect(context.Background())

	health, err := p.Health(ctx)
	if err != nil {
		printHealthTable(rootLogger, name, "Mythic", "Error", host, version,
			fmt.Sprintf("%s; %s", composeNote, err.Error()))
		return
	}

	status := "Unhealthy"
	if health.Healthy {
		status = "Running"
	}
	printHealthTable(rootLogger, name, "Mythic", status, host, version,
		fmt.Sprintf("%s; %s", composeNote, health.Message))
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

func displayExecStatus(p *execprovider.Provider) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	name := p.Name()

	if err := p.Connect(ctx); err != nil {
		printHealthTable(rootLogger, name, "Exec", "No config", "", "", err.Error())
		return
	}

	health, err := p.Health(ctx)
	if err != nil {
		printHealthTable(rootLogger, name, "Exec", "Error", "", "", err.Error())
		return
	}

	if health.Healthy {
		printHealthTable(rootLogger, name, "Exec", "Running", "", "", health.Message)
	} else {
		printHealthTable(rootLogger, name, "Exec", "Stopped", "", "", health.Message)
	}
}
