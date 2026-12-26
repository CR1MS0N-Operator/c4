package cmd

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/output"
	"github.com/spf13/cobra"
)

// stopCmd stops a running C2 instance.
var stopCmd = &cobra.Command{
	Use:   "stop <c2>",
	Short: "Stop a running C2 instance",
	Long:  `Stop a C2 instance. Mythic and Adaptix keep Compose containers, volumes and data; Sliver terminates only its tracked daemon process.`,
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c2 := args[0]
		switch c2 {
		case "mythic":
			nameFlag, _ := cmd.Flags().GetString("name")
			return stopMythic(mythicProject(nameFlag, c2))
		case "adaptix":
			nameFlag, _ := cmd.Flags().GetString("name")
			return stopAdaptix(instanceProject(nameFlag, c2))
		case "sliver":
			nameFlag, _ := cmd.Flags().GetString("name")
			p, err := sliverProvider(nameFlag)
			if err != nil {
				return err
			}
			return stopSliver(p)
		default:
			return fmt.Errorf("unknown C2: %q (supported: mythic, adaptix, sliver)", c2)
		}
	},
}

func stopMythic(name string) error {
	p, err := configuredMythicProvider(name)
	if err != nil {
		return err
	}
	localPath := rootConfig.Mythic.LocalPath

	rootLogger.Info().Str("name", name).Str("path", localPath).Msg("stopping Mythic")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if err := p.Stop(ctx); err != nil {
		return err
	}

	if isJSONOutput() {
		return output.WriteJSON(os.Stdout, "stop", output.LifecycleResult{
			Action:       "stop",
			C2:           "mythic",
			Instance:     output.Sanitize(name),
			ProviderKind: "native",
			Status:       "Stopped",
			Message:      "containers kept; use destroy for full teardown",
		})
	}

	fmt.Printf("Mythic '%s' stopped (containers kept; use destroy for full teardown)\n", name)
	return nil
}

func init() {
	stopCmd.Flags().String("name", "", "instance name (defaults to c2 name)")
}
