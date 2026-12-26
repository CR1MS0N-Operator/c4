package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/detect"
	"github.com/CR1MS0N-Operator/c4/pkg/output"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// detectCmd scans for installed C2 frameworks.
var detectCmd = &cobra.Command{
	Use:   "detect",
	Short: "Auto-detect installed C2 frameworks",
	Long:  `Scan the system for installed C2 frameworks (install paths, Docker containers, processes, existing exec provider configs).`,
	RunE: func(cmd *cobra.Command, args []string) error {
		apply, _ := cmd.Flags().GetBool("apply")
		asJSON, _ := cmd.Flags().GetBool("json")
		return runDetect(apply, asJSON)
	},
}

func runDetect(apply, asJSON bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	provDir, _ := providersDir()
	r := detect.NewWithProvidersDir(provDir)
	results := r.RunAll(ctx)

	if asJSON || isJSONOutput() {
		clean := make([]detect.DetectionResult, 0, len(results))
		for _, res := range results {
			res.Name = output.Sanitize(res.Name)
			res.Path = output.Sanitize(res.Path)
			clean = append(clean, res)
		}
		return output.WriteJSON(os.Stdout, "detect", clean)
	}

	if len(results) == 0 {
		fmt.Println("No C2 frameworks detected.")
		return nil
	}

	fmt.Printf("%-12s %-10s %-36s %-8s %-6s %-10s\n", "NAME", "TYPE", "PATH", "RUNNING", "PORT", "CONFIDENCE")
	fmt.Println("──────────────────────────────────────────────────────────────────────────────────────")
	for _, res := range results {
		path := res.Path
		if path == "" {
			path = "-"
		}
		running := "no"
		if res.Running {
			running = "yes"
		}
		port := "-"
		if res.Port > 0 {
			port = fmt.Sprintf("%d", res.Port)
		}
		fmt.Printf("%-12s %-10s %-36s %-8s %-6s %-10.0f%%\n", sanitizeField(res.Name), sanitizeField(string(res.Type)), sanitizeField(path), running, port, res.Confidence*100)
	}

	if apply {
		return applyDetect(results)
	}
	return nil
}

type generatedExecProvider struct {
	Type     string `yaml:"type"`
	Name     string `yaml:"name"`
	StartCmd string `yaml:"start"`
	StopCmd  string `yaml:"stop"`
	Health   struct {
		Cmd string `yaml:"cmd"`
	} `yaml:"health"`
	Timeout int `yaml:"timeout"`
}

// detectedExecProviderYAML renders the placeholder exec config for one
// detected framework. Names are strict instance identifiers before they are
// used in a file name; paths can still contain shell or YAML metacharacters
// because operator home directories are outside c4's control, so both shell
// quoting and YAML encoding come from real encoders rather than interpolation.
func detectedExecProviderYAML(res detect.DetectionResult) ([]byte, error) {
	if err := provider.ValidateInstanceName(res.Name); err != nil {
		return nil, err
	}
	doc := generatedExecProvider{
		Type:     "exec",
		Name:     res.Name,
		StartCmd: "echo " + provider.ShellQuote(fmt.Sprintf("start %s — configure me in %s", res.Name, res.Path)),
		StopCmd:  "echo " + provider.ShellQuote("stop "+res.Name),
		Timeout:  30,
	}
	doc.Health.Cmd = "echo ok"
	return yaml.Marshal(doc)
}

func applyDetect(results []detect.DetectionResult) error {
	providersDir, err := providersDir()
	if err != nil {
		return fmt.Errorf("providers dir: %w", err)
	}
	if err := config.EnsurePrivateDir(providersDir); err != nil {
		return fmt.Errorf("create providers dir: %w", err)
	}

	applied := 0
	for _, res := range results {
		if res.Type == provider.TypeMythic || res.Type == provider.TypeSliver || res.Type == provider.TypeExec {
			// Skip Mythic and Sliver — already first-class in c4.toml, not exec config
			// Skip exec — already configured
			continue
		}
		content, err := detectedExecProviderYAML(res)
		if err != nil {
			fmt.Printf("  Skipped %s: invalid provider name\n", sanitizeField(res.Name))
			continue
		}
		yamlPath := filepath.Join(providersDir, res.Name+".yaml")
		file, err := os.OpenFile(yamlPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if os.IsExist(err) {
				continue // already exists, including as a symlink
			}
			return fmt.Errorf("create %s: %w", yamlPath, err)
		}
		if _, err := file.Write(content); err != nil {
			_ = file.Close()
			_ = os.Remove(yamlPath)
			return fmt.Errorf("write %s: %w", yamlPath, err)
		}
		if err := file.Close(); err != nil {
			_ = os.Remove(yamlPath)
			return fmt.Errorf("close %s: %w", yamlPath, err)
		}
		fmt.Printf("  Created %s\n", yamlPath)
		applied++
	}

	if applied == 0 {
		fmt.Println("No new providers to generate.")
	} else {
		fmt.Printf("Generated %d provider config(s). Edit them to add real start/stop/health commands.\n", applied)
	}
	return nil
}

func init() {
	detectCmd.Flags().Bool("apply", false, "generate scaffold exec-provider YAML files for detected non-native frameworks")
	detectCmd.Flags().Bool("json", false, "output as JSON (compatibility alias for --output json)")
}
