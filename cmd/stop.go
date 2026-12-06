package cmd

import (
	"context"
	"fmt"
	"time"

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
	dm, localPath, err := mythicCompose()
	if err != nil {
		return err
	}

	rootLogger.Info().Str("name", name).Str("path", localPath).Msg("stopping Mythic")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// docker compose exits zero even when the project does not exist, so
	// verify there is something to stop instead of reporting a silent no-op.
	containers, err := dm.ProjectContainers(ctx, name)
	if err != nil {
		return fmt.Errorf("check Mythic project '%s': %w", name, err)
	}
	if len(containers) == 0 {
		return fmt.Errorf("no Compose project '%s' found; use --name if the instance runs under a different project name", name)
	}

	if err := dm.Stop(ctx, name, localPath); err != nil {
		return fmt.Errorf("stopping Mythic: %w", err)
	}

	fmt.Printf("Mythic '%s' stopped (containers kept; use destroy for full teardown)\n", name)
	return nil
}

func init() {
	stopCmd.Flags().String("name", "", "instance name (defaults to c2 name)")
}
