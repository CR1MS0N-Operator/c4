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

// payloadCmd manages C2 payloads.
var payloadCmd = &cobra.Command{
	Use:   "payload",
	Short: "Manage C2 payloads",
	Long:  `List C2 payloads.`,
}

func printPayloadTable(payloads []provider.Payload) {
	fmt.Printf("%-6s %-30s %-16s %-12s %-36s\n", "ID", "NAME", "TYPE", "FORMAT", "UUID")
	fmt.Println("──────────────────────────────────────────────────────────────────────────────────────────────")
	for _, p := range payloads {
		fmt.Printf("%-6s %-30s %-16s %-12s %-36s\n", sanitizeField(p.ID), sanitizeField(p.Name), sanitizeField(p.Type), sanitizeField(p.Format), sanitizeField(p.FilePath))
	}
}

// payloadListCmd lists payloads.
var payloadListCmd = &cobra.Command{
	Use:   "list [c2]",
	Short: "List payloads",
	Long:  `List payloads from a provider. Defaults to mythic.`,
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		targetC2 := "mythic"
		if len(args) == 1 {
			targetC2 = args[0]
		}
		switch targetC2 {
		case "mythic":
			return listMythicPayloads()
		default:
			return fmt.Errorf("unknown C2: %q (supported: mythic)", targetC2)
		}
	},
}

func listMythicPayloads() error {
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

	payloads, err := p.Payloads(ctx)
	if err != nil {
		return fmt.Errorf("failed to list payloads: %w", err)
	}

	if isJSONOutput() {
		clean := make([]provider.Payload, 0, len(payloads))
		for _, p := range payloads {
			p.ID = output.Sanitize(p.ID)
			p.Name = output.Sanitize(p.Name)
			p.Type = output.Sanitize(p.Type)
			p.Format = output.Sanitize(p.Format)
			p.FilePath = output.Sanitize(p.FilePath)
			clean = append(clean, p)
		}
		return output.WriteJSON(os.Stdout, "payload list", clean)
	}

	if len(payloads) == 0 {
		fmt.Println("No payloads found.")
		return nil
	}

	printPayloadTable(payloads)
	return nil
}

func init() {
	payloadCmd.AddCommand(payloadListCmd)
}
