package cmd

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/adaptix"
	"github.com/CR1MS0N-Operator/c4/pkg/output"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
)

// adaptixDeployTimeout covers the source checkout build as well as starting
// the runtime; compiling AdaptixC2 and its extenders can take far longer
// than the usual compose operation.
const adaptixDeployTimeout = 30 * time.Minute

func newAdaptixProvider(name string) (*adaptix.AdaptixProvider, error) {
	if rootConfig == nil {
		return nil, fmt.Errorf("config not loaded")
	}
	return adaptix.NewAdaptixProvider(name, rootConfig.Adaptix, rootConfig.Docker.Socket), nil
}

func deployAdaptix(name string) error {
	p, err := newAdaptixProvider(name)
	if err != nil {
		return err
	}

	rootLogger.Info().Str("name", name).Str("path", p.LocalPath()).Msg("deploying Adaptix")

	ctx, cancel := context.WithTimeout(context.Background(), adaptixDeployTimeout)
	defer cancel()

	if err := p.Deploy(ctx); err != nil {
		return fmt.Errorf("deploy Adaptix '%s': %w", name, err)
	}

	address := p.RuntimeAddress(ctx)
	if isJSONOutput() {
		return output.WriteJSON(os.Stdout, "deploy", output.LifecycleResult{
			Action:       "deploy",
			C2:           "adaptix",
			Instance:     output.Sanitize(name),
			ProviderKind: "native",
			Status:       "Running",
			Endpoint:     output.Sanitize(address),
		})
	}

	fmt.Printf("Adaptix '%s' deployed\n", name)
	if address != "" {
		fmt.Printf("  Teamserver listener: %s\n", sanitizeField(address))
	} else {
		fmt.Printf("  Teamserver profile: %s\n", filepath.Join(p.LocalPath(), "AdaptixServer", "server-dist", "profile.yaml"))
	}
	return nil
}

func startAdaptix(name string) error {
	p, err := newAdaptixProvider(name)
	if err != nil {
		return err
	}

	rootLogger.Info().Str("name", name).Str("path", p.LocalPath()).Msg("starting Adaptix")

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if err := p.Start(ctx); err != nil {
		return fmt.Errorf("start Adaptix '%s': %w", name, err)
	}
	if isJSONOutput() {
		return output.WriteJSON(os.Stdout, "start", output.LifecycleResult{
			Action:       "start",
			C2:           "adaptix",
			Instance:     output.Sanitize(name),
			ProviderKind: "native",
			Status:       "Running",
		})
	}
	fmt.Printf("Adaptix '%s' started\n", name)
	return nil
}

func stopAdaptix(name string) error {
	p, err := newAdaptixProvider(name)
	if err != nil {
		return err
	}

	rootLogger.Info().Str("name", name).Str("path", p.LocalPath()).Msg("stopping Adaptix")

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	if err := p.Stop(ctx); err != nil {
		return fmt.Errorf("stop Adaptix '%s': %w", name, err)
	}
	if isJSONOutput() {
		return output.WriteJSON(os.Stdout, "stop", output.LifecycleResult{
			Action:       "stop",
			C2:           "adaptix",
			Instance:     output.Sanitize(name),
			ProviderKind: "native",
			Status:       "Stopped",
			Message:      "containers kept; use destroy for full teardown",
		})
	}
	fmt.Printf("Adaptix '%s' stopped (containers kept; use destroy for full teardown)\n", name)
	return nil
}

// destroyAdaptix verifies project ownership before prompting, then lets the
// provider re-check immediately before teardown so a project removed while
// the prompt is open is still reported accurately.
func destroyAdaptix(p *adaptix.AdaptixProvider, force bool, reader *bufio.Reader) error {
	checkCtx, checkCancel := context.WithTimeout(context.Background(), 30*time.Second)
	exists, err := p.ProjectExists(checkCtx)
	checkCancel()
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("no Adaptix compose project '%s' found (nothing was destroyed); use --name if the instance runs under a different project name", p.Name())
	}

	if !force {
		fmt.Printf("Are you sure you want to destroy the Adaptix instance '%s' (containers, networks and volumes)? [y/N]: ", p.Name())
		resp, err := readAnswer(reader)
		if err != nil {
			return err
		}
		if !isYes(resp) {
			fmt.Println("Destroy cancelled.")
			return nil
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := p.Destroy(ctx); err != nil {
		return fmt.Errorf("destroy Adaptix '%s': %w", p.Name(), err)
	}
	if isJSONOutput() {
		return output.WriteJSON(os.Stdout, "destroy", output.LifecycleResult{
			Action:       "destroy",
			C2:           "adaptix",
			Instance:     output.Sanitize(p.Name()),
			ProviderKind: "native",
			Status:       "Destroyed",
			Message:      fmt.Sprintf("compose project %s and managed volumes removed", p.Name()),
		})
	}
	fmt.Printf("Adaptix '%s' destroyed (compose project %s, volumes removed)\n", p.Name(), p.Name())
	return nil
}

func collectAdaptixStatus(name string) healthStatus {
	cfg := rootConfig.Adaptix
	p := adaptix.NewAdaptixProvider(name, cfg, rootConfig.Docker.Socket)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if cfg.LocalPath == "" {
		return healthStatus{name: name, c2Type: "Adaptix", status: "No config", message: "adaptix.local_path not configured"}
	}
	if err := p.Connect(ctx); err != nil {
		return healthStatus{name: name, c2Type: "Adaptix", status: "Error", message: err.Error()}
	}

	status, err := p.StatusWithAddress(ctx)
	if err != nil {
		return healthStatus{name: name, c2Type: "Adaptix", status: "Error", message: err.Error()}
	}

	state := "Stopped"
	host := ""
	if !status.Deployed {
		state = "Not deployed"
	} else {
		host = status.Address
		if status.Status == provider.StatusRunning {
			state = "Running"
		}
	}
	return healthStatus{name: name, c2Type: "Adaptix", status: state, host: host, message: status.Message}
}
