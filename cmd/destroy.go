package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/execprovider"
	"github.com/spf13/cobra"
)

// destroyCmd tears down a C2 instance.
var destroyCmd = &cobra.Command{
	Use:   "destroy <c2>",
	Short: "Destroy a C2 instance",
	Long:  `Destroy a deployed C2 instance. Use --force to skip confirmation. Use --exec when a wrapper name collides with a native provider.`,
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c2 := args[0]
		force, _ := cmd.Flags().GetBool("force")
		nameFlag, _ := cmd.Flags().GetString("name")

		forceExec, _ := cmd.Flags().GetBool("exec")
		if !forceExec && c2 == "mythic" {
			name := mythicProject(nameFlag, c2)
			dm, localPath, err := mythicCompose()
			if err != nil {
				return err
			}
			return destroyMythic(dm, localPath, mythicDataDir, name, force, bufio.NewReader(os.Stdin))
		}
		if !forceExec && c2 == "sliver" {
			p, err := sliverProvider(nameFlag)
			if err != nil {
				return err
			}
			return destroySliver(p, force, bufio.NewReader(os.Stdin))
		}

		if !forceExec && c2 == "adaptix" {
			name := instanceProject(nameFlag, c2)
			p, err := newAdaptixProvider(name)
			if err != nil {
				return err
			}
			return destroyAdaptix(p, force, bufio.NewReader(os.Stdin))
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

// readAnswer reads one confirmation line and returns it trimmed and
// lowercased. EOF is not an error: an unterminated final line (piped input
// without a trailing newline) still counts as its answer, and bare EOF
// yields the empty string so callers apply their own default. Prompts on the
// same logical flow must share one bufio.Reader so piped input buffered by
// an earlier read is not lost to a later one.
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

// lookupProjectInventory reads the container and volume inventory that
// decides whether teardown has work to do. The two Docker daemon queries are
// independent, so they run concurrently; callers still report container errors
// before volume errors as they did when the lookups were serial.
func lookupProjectInventory(ctx context.Context, cc composeControl, name string) (containers, volumes []string, containerErr, volumeErr error) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		containers, containerErr = cc.ProjectContainers(ctx, name)
	}()
	go func() {
		defer wg.Done()
		volumes, volumeErr = cc.ProjectVolumes(ctx, name)
	}()
	wg.Wait()
	return containers, volumes, containerErr, volumeErr
}

// destroyMythic tears down the Mythic Compose project (containers, networks
// and named volumes) and then offers to purge the host-side Mythic data
// directory. The data purge always asks for confirmation, even with --force,
// because it deletes files outside Docker.
//
// Safety: compose exits zero even when the named project does not exist, so
// the purge must never be inferred from down succeeding. The project is
// required to have containers before anything is torn down, and the purge is
// only offered when no remaining container still mounts the data directory.
func destroyMythic(cc composeControl, localPath string, dataDirFn func() (string, error), name string, force bool, reader *bufio.Reader) error {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	// Docker teardown has work to do when the project has containers or
	// leftover compose-labeled volumes (down without -v leaves those behind).
	// The stricter host-directory guard in purgeMythicData is separate:
	// leftover volumes alone never prove the data directory belongs to this
	// project.
	containers, volumes, containerErr, volumeErr := lookupProjectInventory(ctx, cc, name)
	if containerErr != nil {
		return fmt.Errorf("check Mythic project '%s': %w", name, containerErr)
	}
	if volumeErr != nil {
		return fmt.Errorf("check Mythic project '%s' volumes: %w", name, volumeErr)
	}
	if len(containers) == 0 && len(volumes) == 0 {
		return fmt.Errorf("no Compose project '%s' found (nothing was destroyed); use --name if the instance runs under a different project name", name)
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

	if err := cc.Down(ctx, name, localPath, true); err != nil {
		return fmt.Errorf("destroy Mythic '%s': %w", name, err)
	}

	// down -v removes only volumes declared in the current compose file.
	// Volumes retired by an upgrade (renamed or dropped declarations) still
	// carry the project label, so destroy removes them explicitly — except
	// volumes the effective compose model declares external, which the
	// operator means to survive teardown — and verifies nothing else is
	// left behind instead of reporting success early.
	remaining, err := cc.RemoveRetiredVolumes(ctx, name, localPath)
	if err != nil {
		return fmt.Errorf("clean up leftover volumes of Mythic project '%s': %w", name, err)
	}
	if len(remaining) > 0 {
		fmt.Printf("Mythic '%s' destroyed (compose project %s; warning: volumes still present: %s)\n", name, name, strings.Join(remaining, ", "))
	} else {
		fmt.Printf("Mythic '%s' destroyed (compose project %s, volumes removed)\n", name, name)
	}

	// Leftover volumes alone never prove the configured data directory
	// belongs to this project: with no containers found at lookup, the docker
	// teardown stands but the host-directory purge is not even offered.
	if len(containers) == 0 {
		return nil
	}

	// The host path is resolved only now: it is a local-filesystem concern
	// of the optional purge, and an operator who cannot traverse the data
	// directory's parent is still entitled to tear the Compose project down.
	// Failing closed here means the purge is impossible, so the failure is
	// reported and the data left alone — the Docker teardown already stands.
	dataDir, err := dataDirFn()
	if err != nil {
		fmt.Printf("Mythic data purge skipped: %v\n", err)
		return nil
	}

	return purgeMythicData(cc, dataDir, reader)
}

// purgeMythicData offers to delete the Mythic data directory, but only when
// no running container still mounts it — another installation using the same
// directory must not lose its data. The prompt defaults to no; EOF
// (non-interactive input) also means no.
func purgeMythicData(cc composeControl, dataDir string, reader *bufio.Reader) error {
	if dataDir == "" {
		// No configured data directory: there is nothing to purge, and the
		// empty path must never reach ReadDir/RemoveAll as a substitute for
		// the working directory.
		return nil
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

	inUseCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	inUse, err := cc.MountsInUse(inUseCtx, dataDir)
	if err != nil {
		return fmt.Errorf("check whether Mythic data directory %q is still in use: %w", dataDir, err)
	}
	if inUse {
		fmt.Printf("Kept Mythic data at %s: a running container still mounts it (another installation may be using it)\n", dataDir)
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

	// The operator may have taken minutes to answer; another project can have
	// mounted the directory meanwhile. Recheck as close to deletion as
	// possible — the first check only keeps an unsafe prompt from appearing.
	recheckCtx, recheckCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer recheckCancel()
	inUse, err = cc.MountsInUse(recheckCtx, dataDir)
	if err != nil {
		return fmt.Errorf("recheck whether Mythic data directory %q is still in use: %w", dataDir, err)
	}
	if inUse {
		fmt.Printf("Kept Mythic data at %s: a container mounted it while confirmation was open\n", dataDir)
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
	destroyCmd.Flags().Bool("exec", false, "select an exec provider even when its name collides with a native provider")
}
