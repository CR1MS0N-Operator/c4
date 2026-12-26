package cmd

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/output"
	"github.com/CR1MS0N-Operator/c4/pkg/sliver"
)

// sliverProvider resolves the same instance name across all lifecycle verbs.
// The default instance uses [sliver].root_dir directly; custom instances use
// disjoint suffixed sibling roots derived inside pkg/sliver.
func sliverProvider(nameFlag string) (*sliver.Provider, error) {
	if rootConfig == nil {
		return nil, fmt.Errorf("config not loaded")
	}
	name := mythicProject(nameFlag, sliver.DefaultName)
	if err := sliver.ValidateInstanceName(name); err != nil {
		return nil, err
	}
	instanceConfig, baseRoot := sliver.InstanceConfigWithBase(rootConfig.Sliver, name)
	return sliver.NewProvider(name, instanceConfig, baseRoot), nil
}

func deploySliver(p *sliver.Provider) error {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if err := p.Deploy(ctx); err != nil {
		return err
	}
	if isJSONOutput() {
		return output.WriteJSON(os.Stdout, "deploy", output.LifecycleResult{
			Action:       "deploy",
			C2:           "sliver",
			Instance:     output.Sanitize(p.Name()),
			ProviderKind: "native",
			Status:       "Running",
			Endpoint:     output.Sanitize(p.Endpoint()),
		})
	}
	fmt.Printf("Sliver '%s' started\n", p.Name())
	fmt.Printf("  Multiplayer listener: %s\n", p.Endpoint())
	fmt.Printf("  Root: %s\n", p.RootDir())
	fmt.Printf("  Log: %s\n", p.LogPath())
	return nil
}

func stopSliver(p *sliver.Provider) error {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if err := p.Stop(ctx); err != nil {
		return err
	}
	if isJSONOutput() {
		return output.WriteJSON(os.Stdout, "stop", output.LifecycleResult{
			Action:       "stop",
			C2:           "sliver",
			Instance:     output.Sanitize(p.Name()),
			ProviderKind: "native",
			Status:       "Stopped",
		})
	}
	fmt.Printf("Sliver '%s' stopped\n", p.Name())
	return nil
}

// destroySliver stops only the verified c4-managed daemon and then offers a
// separately-confirmed host data purge. The purge always asks, even with
// --force, because it deletes files outside the process supervisor.
func destroySliver(p *sliver.Provider, force bool, reader *bufio.Reader) error {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	_, state, err := p.TrackedState()
	if err != nil {
		return err
	}
	hasData, err := p.RootHasData()
	if err != nil {
		return fmt.Errorf("check Sliver data directory %q: %w", p.RootDir(), err)
	}
	if state == "absent" && !hasData {
		return fmt.Errorf("no Sliver instance '%s' found (nothing was destroyed)", p.Name())
	}

	if !force {
		fmt.Printf("Are you sure you want to destroy the Sliver instance '%s' daemon state? [y/N]: ", p.Name())
		resp, err := readAnswer(reader)
		if err != nil {
			return err
		}
		if !isYes(resp) {
			fmt.Println("Destroy cancelled.")
			return nil
		}
	}

	if err := p.Destroy(ctx); err != nil {
		return err
	}
	if isJSONOutput() {
		var warnings []string
		if hasData {
			warnings = append(warnings, "host data purge skipped in non-interactive JSON mode")
		}
		return output.WriteJSON(os.Stdout, "destroy", output.LifecycleResult{
			Action:       "destroy",
			C2:           "sliver",
			Instance:     output.Sanitize(p.Name()),
			ProviderKind: "native",
			Status:       "Destroyed",
			DataPurged:   false,
		}, warnings...)
	}
	fmt.Printf("Sliver '%s' destroyed\n", p.Name())
	return purgeSliverData(p, reader)
}

// purgeSliverData deletes the instance root only after proving no live process
// still advertises it through SLIVER_ROOT_DIR. If that cannot be proven, the
// files are left in place and the operator is told why.
func purgeSliverData(p *sliver.Provider, reader *bufio.Reader) error {
	// RootInUse validates and canonicalizes the root before any path is used
	// for data checks or deletion. This keeps symlink resolution consistent even
	// when purgeSliverData is exercised outside the normal destroy flow.
	inUse, err := p.RootInUse()
	if err != nil {
		fmt.Printf("Data directory not purged: cannot verify no process uses %q (%v).\n", p.RootDir(), err)
		return nil
	}
	if inUse {
		fmt.Printf("Data directory not purged: a live process still uses %q.\n", p.RootDir())
		return nil
	}

	dataDir := p.RootDir()
	if dataDir == "" {
		return fmt.Errorf("refusing to purge empty Sliver data directory")
	}
	hasData, err := p.RootHasData()
	if err != nil {
		return fmt.Errorf("check Sliver data directory %q: %w", dataDir, err)
	}
	if !hasData {
		return nil
	}

	fmt.Printf("Also delete all Sliver files under %q? [y/N]: ", dataDir)
	resp, err := readAnswer(reader)
	if err != nil {
		return err
	}
	if !isYes(resp) {
		fmt.Println("Data directory purge cancelled.")
		return nil
	}

	inUse, err = p.RootInUse()
	if err != nil {
		fmt.Printf("Data directory not purged: cannot verify no process uses %q (%v).\n", dataDir, err)
		return nil
	}
	if inUse {
		fmt.Printf("Data directory not purged: a live process still uses %q.\n", dataDir)
		return nil
	}
	if err := os.RemoveAll(dataDir); err != nil {
		return fmt.Errorf("purge Sliver data directory %q: %w", dataDir, err)
	}
	fmt.Printf("Purged %s\n", dataDir)
	return nil
}
