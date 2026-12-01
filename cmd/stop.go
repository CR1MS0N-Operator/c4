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
	Long:  `Stop a C2 instance via Docker Compose down.`,
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c2 := args[0]
		switch c2 {
		case "mythic":
			return stopMythic(cmd, c2)
		default:
			return fmt.Errorf("unknown C2: %q (supported: mythic)", c2)
		}
	},
}

func stopMythic(cmd *cobra.Command, c2 string) error {
	name, err := mythicProject(cmd, c2)
	if err != nil {
		return err
	}
	dm, localPath, err := mythicCompose()
	if err != nil {
		return err
	}

	rootLogger.Info().Str("name", name).Str("path", localPath).Msg("stopping Mythic")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if err := dm.Down(ctx, name, localPath, false); err != nil {
		return fmt.Errorf("stopping Mythic: %w", err)
	}

	fmt.Printf("Mythic '%s' stopped\n", name)
	return nil
}

func init() {
	stopCmd.Flags().String("name", "", "instance name (defaults to c2 name)")
}
