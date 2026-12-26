package cmd

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/output"
	"github.com/spf13/cobra"
)

// startCmd starts an existing C2 instance.
var startCmd = &cobra.Command{
	Use:   "start <c2>",
	Short: "Start an existing C2 instance",
	Long:  `Start a previously deployed or stopped C2 instance. Mythic and Adaptix use Docker Compose; Sliver uses its tracked daemon process.`,
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c2 := args[0]
		switch c2 {
		case "mythic":
			nameFlag, _ := cmd.Flags().GetString("name")
			return startMythic(mythicProject(nameFlag, c2))
		case "adaptix":
			nameFlag, _ := cmd.Flags().GetString("name")
			return startAdaptix(instanceProject(nameFlag, c2))
		case "sliver":
			nameFlag, _ := cmd.Flags().GetString("name")
			p, err := sliverProvider(nameFlag)
			if err != nil {
				return err
			}
			return deploySliver(p)
		default:
			return fmt.Errorf("unknown C2: %q (supported: mythic, adaptix, sliver)", c2)
		}
	},
}

func startMythic(name string) error {
	p, err := configuredMythicProvider(name)
	if err != nil {
		return err
	}
	localPath := rootConfig.Mythic.LocalPath

	rootLogger.Info().Str("name", name).Str("path", localPath).Msg("starting Mythic")

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	if err := p.Start(ctx); err != nil {
		return err
	}

	web, graphQL := mythicURLs(rootConfig.Mythic)
	if isJSONOutput() {
		return output.WriteJSON(os.Stdout, "start", output.LifecycleResult{
			Action:       "start",
			C2:           "mythic",
			Instance:     output.Sanitize(name),
			ProviderKind: "native",
			Status:       "Running",
			Endpoint:     output.Sanitize(graphQL),
			Message:      fmt.Sprintf("Web UI: %s", web),
		})
	}

	fmt.Printf("Mythic '%s' started\n", name)
	fmt.Printf("  Web UI: %s\n", web)
	fmt.Printf("  GraphQL: %s\n", graphQL)
	return nil
}

func init() {
	startCmd.Flags().String("name", "", "instance name (defaults to c2 name)")
}
