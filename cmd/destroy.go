package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/execprovider"
	"github.com/spf13/cobra"
)

// destroyCmd tears down a C2 instance.
var destroyCmd = &cobra.Command{
	Use:   "destroy <c2>",
	Short: "Destroy a C2 instance",
	Long:  `Destroy a deployed C2 instance. Use --force to skip confirmation.`,
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c2 := args[0]
		force, _ := cmd.Flags().GetBool("force")

		if c2 == "mythic" {
			return destroyMythic(cmd, c2, force, bufio.NewReader(os.Stdin))
		}

		if !force {
			fmt.Printf("Are you sure you want to destroy the %s instance? [y/N]: ", c2)
			resp, err := readAnswer(bufio.NewReader(os.Stdin))
			if err != nil {
				return err
			}
			if !isYes(resp) {
				fmt.Println("Destroy cancelled.")
				return nil
			}
		}

		switch c2 {
		default:
			return destroyExec(c2)
		}
	},
}

// readAnswer reads one confirmation line and returns it trimmed and lowercased.
// EOF yields an empty answer without an error so callers apply their own
// default. Prompts on the same logical flow must share one bufio.Reader so
// piped input buffered by an earlier read is not lost to a later one.
func readAnswer(r *bufio.Reader) (string, error) {
	resp, err := r.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("failed to read confirmation: %w", err)
	}
	return strings.TrimSpace(strings.ToLower(resp)), nil
}

func isYes(answer string) bool {
	return answer == "y" || answer == "yes"
}

// destroyMythic tears down the Mythic Compose project (containers, networks
// and named volumes) and then offers to purge the host-side Mythic data
// directory. The data purge always asks for confirmation, even with --force,
// because it deletes files outside Docker.
func destroyMythic(cmd *cobra.Command, c2 string, force bool, reader *bufio.Reader) error {
	name, err := mythicProject(cmd, c2)
	if err != nil {
		return err
	}
	dm, localPath, err := mythicCompose()
	if err != nil {
		return err
	}

	if !force {
		fmt.Printf("Are you sure you want to destroy the Mythic instance '%s' (containers, networks and volumes)? [y/N]: ", name)
		resp, err := readAnswer(reader)
		if err != nil {
			return err
		}
		if !isYes(resp) {
			fmt.Println("Destroy cancelled.")
			return nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	if err := dm.Down(ctx, name, localPath, true); err != nil {
		return fmt.Errorf("destroy Mythic '%s': %w", name, err)
	}
	fmt.Printf("Mythic '%s' destroyed (compose project %s, volumes removed)\n", name, name)

	return purgeMythicData(reader)
}

// purgeMythicData offers to delete the configured Mythic data directory.
// The prompt defaults to no; EOF (non-interactive input) also means no.
func purgeMythicData(reader *bufio.Reader) error {
	dataDir, err := mythicDataDir()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("check Mythic data directory %q: %w", dataDir, err)
	}
	if len(entries) == 0 {
		return nil
	}

	fmt.Printf("Mythic data directory %s still holds data. Delete it permanently? [y/N]: ", dataDir)
	resp, err := readAnswer(reader)
	if err != nil {
		return err
	}
	if !isYes(resp) {
		fmt.Printf("Kept Mythic data at %s\n", dataDir)
		return nil
	}
	if err := os.RemoveAll(dataDir); err != nil {
		return fmt.Errorf("delete Mythic data directory %q: %w", dataDir, err)
	}
	fmt.Printf("Deleted Mythic data at %s\n", dataDir)
	return nil
}

func destroyExec(name string) error {
	providers, err := loadExecProviders()
	if err != nil {
		return fmt.Errorf("load exec providers: %w", err)
	}

	var target *execprovider.Provider
	for _, p := range providers {
		if p.Name() == name {
			target = p
			break
		}
	}

	if target == nil {
		return fmt.Errorf("unknown C2: %q (no exec provider found in ~/.c4/providers/)", name)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if err := target.Destroy(ctx); err != nil {
		return fmt.Errorf("destroy %s: %w", name, err)
	}

	fmt.Printf("Exec provider '%s' destroyed\n", name)
	return nil
}

func init() {
	destroyCmd.Flags().BoolP("force", "f", false, "skip the destroy confirmation prompt")
	destroyCmd.Flags().String("name", "", "instance name (defaults to c2 name)")
}
