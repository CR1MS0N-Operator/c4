package cmd

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/output"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
	"github.com/spf13/cobra"
)

// callbackCmd manages active callbacks.
var callbackCmd = &cobra.Command{
	Use:   "callback",
	Short: "Manage C2 callbacks",
	Long:  `List active callbacks from C2 providers.`,
}

func printCallbackTable(callbacks []provider.Callback) {
	fmt.Printf("%-6s %-20s %-16s %-12s %-6s %-12s\n", "ID", "AGENT", "HOST", "USER", "PID", "STATUS")
	fmt.Println("────────────────────────────────────────────────────────────────────────────")
	for _, c := range callbacks {
		fmt.Printf("%-6s %-20s %-16s %-12s %-6d %-12s\n", sanitizeField(c.ID), sanitizeField(c.Agent), sanitizeField(c.Host), sanitizeField(c.User), c.PID, sanitizeField(string(c.Status)))
	}
}

// callbackListCmd lists callbacks.
var callbackListCmd = &cobra.Command{
	Use:   "list [c2]",
	Short: "List callbacks",
	Long:  `List active callbacks from a provider. Defaults to mythic.`,
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		targetC2 := "mythic"
		if len(args) == 1 {
			targetC2 = args[0]
		}
		switch targetC2 {
		case "mythic":
			return listMythicCallbacks()
		default:
			return fmt.Errorf("unknown C2: %q (supported: mythic)", targetC2)
		}
	},
}

func listMythicCallbacks() error {
	if rootConfig == nil {
		return fmt.Errorf("config not loaded")
	}
	if rootConfig.Mythic.HasuraSecret == "" {
		return fmt.Errorf("hasura_secret not configured — set it with c4 config set mythic.hasura_secret")
	}

	p, err := configuredMythicProvider("mythic")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := p.Connect(ctx); err != nil {
		return err
	}
	defer p.Disconnect(context.Background())

	callbacks, err := p.Callbacks(ctx)
	if err != nil {
		return fmt.Errorf("failed to list callbacks: %w", err)
	}

	if isJSONOutput() {
		clean := make([]provider.Callback, 0, len(callbacks))
		for _, c := range callbacks {
			c.ID = output.Sanitize(c.ID)
			c.Listener = output.Sanitize(c.Listener)
			c.Agent = output.Sanitize(c.Agent)
			c.Host = output.Sanitize(c.Host)
			c.User = output.Sanitize(c.User)
			clean = append(clean, c)
		}
		return output.WriteJSON(os.Stdout, "callback list", clean)
	}

	if len(callbacks) == 0 {
		fmt.Println("No active callbacks.")
		return nil
	}

	printCallbackTable(callbacks)
	return nil
}

func init() {
	callbackCmd.AddCommand(callbackListCmd)
}
