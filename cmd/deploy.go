package cmd

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/execprovider"
	"github.com/CR1MS0N-Operator/c4/pkg/output"
	"github.com/spf13/cobra"
)

// deployCmd deploys a C2 instance.
var deployCmd = &cobra.Command{
	Use:   "deploy <c2>",
	Short: "Deploy or start a C2 instance",
	Long:  `Deploy or start a C2 instance such as mythic, adaptix, or sliver. For exec providers, runs the configured start command; use --exec when a wrapper name collides with a native provider.`,
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c2 := args[0]
		forceExec, _ := cmd.Flags().GetBool("exec")
		if forceExec {
			return deployExec(c2)
		}
		switch c2 {
		case "mythic":
			nameFlag, _ := cmd.Flags().GetString("name")
			return deployMythic(mythicProject(nameFlag, c2))
		case "adaptix":
			nameFlag, _ := cmd.Flags().GetString("name")
			return deployAdaptix(instanceProject(nameFlag, c2))
		case "sliver":
			nameFlag, _ := cmd.Flags().GetString("name")
			p, err := sliverProvider(nameFlag)
			if err != nil {
				return err
			}
			return deploySliver(p)
		default:
			return deployExec(c2)
		}
	},
}

func deployMythic(name string) error {
	p, err := configuredMythicProvider(name)
	if err != nil {
		return err
	}
	localPath := rootConfig.Mythic.LocalPath

	rootLogger.Info().Str("name", name).Str("path", localPath).Msg("deploying Mythic")

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	if err := p.Deploy(ctx); err != nil {
		return err
	}

	web, graphQL := mythicURLs(rootConfig.Mythic)
	if isJSONOutput() {
		return output.WriteJSON(os.Stdout, "deploy", output.LifecycleResult{
			Action:       "deploy",
			C2:           "mythic",
			Instance:     output.Sanitize(name),
			ProviderKind: "native",
			Status:       "Running",
			Endpoint:     output.Sanitize(graphQL),
			Message:      fmt.Sprintf("Web UI: %s", web),
		})
	}

	fmt.Printf("Mythic '%s' started at %s\n", name, localPath)
	fmt.Printf("  Web UI: %s\n", web)
	fmt.Printf("  GraphQL: %s\n", graphQL)
	return nil
}

func findExecProvider(name string) (*execprovider.Provider, error) {
	providers, loadErr := loadExecProviders()

	var target *execprovider.Provider
	for _, p := range providers {
		if p.Name() == name {
			target = p
			break
		}
	}

	if target == nil {
		if loadErr != nil {
			return nil, fmt.Errorf("load exec providers: %w", loadErr)
		}
		return nil, fmt.Errorf("unknown C2: %q (no exec provider found in ~/.c4/providers/)", name)
	}
	if loadErr != nil {
		rootLogger.Warn().Err(loadErr).Msg("ignoring invalid exec provider configs after finding requested provider")
	}
	return target, nil
}

func deployExec(name string) error {
	target, err := findExecProvider(name)
	if err != nil {
		return err
	}

	rootLogger.Info().Str("name", name).Msg("deploying exec provider")

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	if err := target.Deploy(ctx); err != nil {
		return fmt.Errorf("deploy %s: %w", name, err)
	}

	if isJSONOutput() {
		return output.WriteJSON(os.Stdout, "deploy", output.LifecycleResult{
			Action:       "deploy",
			C2:           output.Sanitize(name),
			Instance:     output.Sanitize(name),
			ProviderKind: "exec",
			Status:       "Running",
		})
	}

	fmt.Printf("Exec provider '%s' started\n", name)
	return nil
}

func init() {
	deployCmd.Flags().String("name", "", "instance name (defaults to c2 name)")
	deployCmd.Flags().Bool("exec", false, "select an exec provider even when its name collides with a native provider")
}
