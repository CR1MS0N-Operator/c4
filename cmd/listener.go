package cmd

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/mythic"
	"github.com/CR1MS0N-Operator/c4/pkg/output"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
	"github.com/spf13/cobra"
)

// listenerCmd manages C2 listeners.
var listenerCmd = &cobra.Command{
	Use:   "listener",
	Short: "Manage C2 listeners",
	Long:  `List, start, and stop C2 listeners (C2 profiles in Mythic).`,
}

func getMythicProvider() (*mythic.MythicProvider, error) {
	return configuredMythicProvider("mythic")
}

func connectMythicProvider(ctx context.Context, p *mythic.MythicProvider) error {
	if rootConfig.Mythic.HasuraSecret == "" {
		return fmt.Errorf("hasura_secret not configured — set it with c4 config set mythic.hasura_secret")
	}
	return p.Connect(ctx)
}

func printListenerTable(listeners []provider.Listener) {
	fmt.Printf("%-4s %-24s %-12s %-10s %-6s %-10s\n", "ID", "NAME", "TYPE", "STATUS", "PORT", "PROVIDER")
	fmt.Println("──────────────────────────────────────────────────────────────────────────────")
	for _, l := range listeners {
		fmt.Printf("%-4s %-24s %-12s %-10s %-6d %-10s\n", sanitizeField(l.ID), sanitizeField(l.Name), sanitizeField(l.Type), sanitizeField(string(l.Status)), l.Port, sanitizeField(string(l.Provider)))
	}
}

// listenerListCmd lists listeners.
var listenerListCmd = &cobra.Command{
	Use:   "list [c2]",
	Short: "List listeners",
	Long:  `List C2 profiles from a provider. Defaults to mythic.`,
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		targetC2 := "mythic"
		if len(args) == 1 {
			targetC2 = args[0]
		}

		switch targetC2 {
		case "mythic":
			return listMythicListeners()
		default:
			return fmt.Errorf("unknown C2: %q (supported: mythic)", targetC2)
		}
	},
}

func listMythicListeners() error {
	p, err := getMythicProvider()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := connectMythicProvider(ctx, p); err != nil {
		return err
	}
	defer p.Disconnect(context.Background())

	listeners, err := p.Listeners(ctx)
	if err != nil {
		return fmt.Errorf("failed to list listeners: %w", err)
	}

	if isJSONOutput() {
		clean := make([]provider.Listener, 0, len(listeners))
		for _, l := range listeners {
			l.ID = output.Sanitize(l.ID)
			l.Name = output.Sanitize(l.Name)
			l.Type = output.Sanitize(l.Type)
			l.Host = output.Sanitize(l.Host)
			clean = append(clean, l)
		}
		return output.WriteJSON(os.Stdout, "listener list", clean)
	}

	if len(listeners) == 0 {
		fmt.Println("No C2 profiles found.")
		return nil
	}

	printListenerTable(listeners)
	return nil
}

// listenerStartCmd starts a listener.
var listenerStartCmd = &cobra.Command{
	Use:   "start <name>",
	Short: "Start a listener",
	Long:  `Start a C2 profile by name. Creates it if it doesn't exist.`,
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		targetC2, _ := cmd.Flags().GetString("c2")
		if targetC2 == "" {
			targetC2 = "mythic"
		}

		switch targetC2 {
		case "mythic":
			return startMythicListener(name)
		default:
			return fmt.Errorf("unknown C2: %q (supported: mythic)", targetC2)
		}
	},
}

func startMythicListener(name string) error {
	p, err := getMythicProvider()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := connectMythicProvider(ctx, p); err != nil {
		return err
	}
	defer p.Disconnect(context.Background())

	result, err := p.StartListener(ctx, provider.Listener{Name: name})
	if err != nil {
		return fmt.Errorf("failed to start listener %q: %w", name, err)
	}

	if isJSONOutput() {
		result.ID = output.Sanitize(result.ID)
		result.Name = output.Sanitize(result.Name)
		result.Type = output.Sanitize(result.Type)
		result.Host = output.Sanitize(result.Host)
		return output.WriteJSON(os.Stdout, "listener start", result)
	}

	fmt.Printf("Listener %q (ID: %s) started\n", sanitizeField(result.Name), sanitizeField(result.ID))
	return nil
}

// listenerStopCmd stops a listener.
var listenerStopCmd = &cobra.Command{
	Use:   "stop <id>",
	Short: "Stop a listener",
	Long:  `Stop a C2 profile by numeric ID.`,
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id := args[0]
		targetC2, _ := cmd.Flags().GetString("c2")
		if targetC2 == "" {
			targetC2 = "mythic"
		}

		switch targetC2 {
		case "mythic":
			return stopMythicListener(id)
		default:
			return fmt.Errorf("unknown C2: %q (supported: mythic)", targetC2)
		}
	},
}

func stopMythicListener(id string) error {
	p, err := getMythicProvider()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := connectMythicProvider(ctx, p); err != nil {
		return err
	}
	defer p.Disconnect(context.Background())

	if err := p.StopListener(ctx, id); err != nil {
		return fmt.Errorf("failed to stop listener %s: %w", id, err)
	}

	if isJSONOutput() {
		return output.WriteJSON(os.Stdout, "listener stop", output.LifecycleResult{
			Action:       "listener stop",
			C2:           "mythic",
			Instance:     output.Sanitize(id),
			ProviderKind: "native",
			Status:       "Stopped",
		})
	}

	fmt.Printf("Listener %s stopped\n", id)
	return nil
}

func init() {
	listenerStartCmd.Flags().String("c2", "mythic", "C2 provider to use")
	listenerStopCmd.Flags().String("c2", "mythic", "C2 provider to use")
	listenerCmd.AddCommand(listenerListCmd)
	listenerCmd.AddCommand(listenerStartCmd)
	listenerCmd.AddCommand(listenerStopCmd)
}
