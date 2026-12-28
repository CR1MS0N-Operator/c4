// Package detect auto-discovers installed C2 frameworks on the local system.
//
// Result contract: every function in this package that returns []DetectionResult
// returns a non-nil slice. An empty slice means "nothing was found"; nil is
// never a valid return value. Callers depend on this — json.Marshal of a nil
// slice yields `null` instead of `[]`, and `c4 detect --json` must emit an
// empty JSON array rather than null.
//
// Sub-checks are aggregated by RunAll, where a nil result is indistinguishable
// from an empty one, so no sub-check signals failure by returning nil. A check
// that cannot run (missing directory, tool not installed, command failed)
// reports zero results, the same as a scan that ran and found nothing. If a
// check ever needs to surface an unrecoverable failure, give it an `error`
// return value instead of reusing nil as a signal.
package detect

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/execprovider"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
)

// DetectionResult describes a C2 framework discovered on the system.
type DetectionResult struct {
	Name       string        `json:"name"`
	Type       provider.Type `json:"type"`
	Path       string        `json:"path,omitempty"`
	Running    bool          `json:"running"`
	Port       int           `json:"port,omitempty"`
	Confidence float64       `json:"confidence"` // 0.0–1.0
}

// Runner runs the detection scans and returns results.
type Runner struct {
	homeDir      string
	providersDir string
	procDir      string // defaults to "/proc" when empty
}

// New creates a new detection runner using the default ~/.c4/providers directory.
func New() *Runner {
	home, _ := os.UserHomeDir()
	provDir := ""
	if home != "" {
		provDir = filepath.Join(home, ".c4", "providers")
	}
	return &Runner{homeDir: home, providersDir: provDir}
}

// NewWithProvidersDir creates a detection runner scanning the specified
// exec-provider YAML directory (falling back to ~/.c4/providers when empty).
func NewWithProvidersDir(providersDir string) *Runner {
	r := New()
	if providersDir != "" {
		r.providersDir = providersDir
	}
	return r
}

// RunAll runs all detection strategies and returns aggregated results.
// The returned slice is always non-nil, even when nothing was detected.
func (r *Runner) RunAll(ctx context.Context) []DetectionResult {
	results := make([]DetectionResult, 0)
	results = append(results, r.checkInstallPaths()...)
	results = append(results, r.checkDocker(ctx)...)
	results = append(results, r.checkProcesses(ctx)...)
	results = append(results, r.checkExecProviders()...)
	return results
}

// checkInstallPaths looks for C2 install directories in ~/Tools/c2/.
// Returns an empty (non-nil) slice when the tools directory does not exist
// or holds no C2 installs — a missing directory is "nothing found", not a failure.
func (r *Runner) checkInstallPaths() []DetectionResult {
	toolsDir := filepath.Join(r.homeDir, "Tools", "c2")
	entries, err := os.ReadDir(toolsDir)
	if err != nil {
		return make([]DetectionResult, 0)
	}

	results := make([]DetectionResult, 0)

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		path := filepath.Join(toolsDir, name)

		switch name {
		case "mythic":
			results = append(results, DetectionResult{
				Name:       "mythic",
				Type:       provider.TypeMythic,
				Path:       path,
				Running:    false, // checked separately
				Confidence: 0.9,
			})
		case "sliver":
			results = append(results, DetectionResult{
				Name:       "sliver",
				Type:       provider.TypeSliver,
				Path:       path,
				Running:    false,
				Confidence: 0.8,
			})
		case "havoc":
			results = append(results, DetectionResult{
				Name:       "havoc",
				Type:       provider.TypeHavoc,
				Path:       path,
				Running:    false,
				Confidence: 0.8,
			})
		default:
			// Generic C2 detected — could have a docker-compose.yml or start script
			if hasFile(path, "docker-compose.yml") || hasFile(path, "start.sh") {
				results = append(results, DetectionResult{
					Name:       name,
					Type:       provider.TypeExec,
					Path:       path,
					Running:    false,
					Confidence: 0.5,
				})
			}
		}
	}
	return results
}

// checkDocker looks for running C2 containers.
// Returns an empty (non-nil) slice when docker is unavailable or the query
// fails — an unreachable daemon means "no containers seen", not a failure.
func (r *Runner) checkDocker(ctx context.Context) []DetectionResult {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "docker", "ps", "--format", "{{.Names}}")
	out, err := cmd.Output()
	if err != nil {
		return make([]DetectionResult, 0)
	}

	results := make([]DetectionResult, 0)
	seen := map[string]bool{}

	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		switch {
		case strings.HasPrefix(line, "mythic_"):
			if !seen["mythic"] {
				results = append(results, DetectionResult{
					Name: "mythic", Type: provider.TypeMythic,
					Running: true, Port: 7443, Confidence: 0.95,
				})
				seen["mythic"] = true
			}
		case strings.HasPrefix(line, "sliver_"):
			if !seen["sliver"] {
				results = append(results, DetectionResult{
					Name: "sliver", Type: provider.TypeSliver,
					Running: true, Confidence: 0.7,
				})
				seen["sliver"] = true
			}
		case strings.HasPrefix(line, "havoc_"):
			if !seen["havoc"] {
				results = append(results, DetectionResult{
					Name: "havoc", Type: provider.TypeHavoc,
					Running: true, Confidence: 0.7,
				})
				seen["havoc"] = true
			}
		}
	}
	return results
}

// checkProcesses looks for C2 server processes by matching executable names
// rather than full command lines, preventing false positives when a tool name
// appears only in another process's arguments.
// Returns an empty (non-nil) slice when the process listing cannot be read —
// an unreadable listing means "no processes seen", not a failure.
func (r *Runner) checkProcesses(ctx context.Context) []DetectionResult {
	if ctx.Err() != nil {
		return make([]DetectionResult, 0)
	}
	procDir := r.procDir
	if procDir == "" {
		procDir = "/proc"
	}
	if names, err := readProcExecNames(ctx, procDir); err == nil {
		return matchProcessNames(names)
	}
	if ctx.Err() != nil {
		return make([]DetectionResult, 0)
	}
	names, err := readPSExecNames(ctx)
	if err != nil {
		return make([]DetectionResult, 0)
	}
	return matchProcessNames(names)
}

func readProcExecNames(ctx context.Context, procDir string) ([]string, error) {
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		pidDir := filepath.Join(procDir, entry.Name())
		if comm, err := os.ReadFile(filepath.Join(pidDir, "comm")); err == nil {
			if name := strings.TrimSpace(string(comm)); name != "" {
				names = append(names, name)
			}
		}
		if cmdline, err := os.ReadFile(filepath.Join(pidDir, "cmdline")); err == nil {
			if name := cmdlineArgv0Base(cmdline); name != "" {
				names = append(names, name)
			}
		}
	}
	return names, nil
}

func cmdlineArgv0Base(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	arg0, _, _ := bytes.Cut(data, []byte{0})
	trimmed := strings.TrimSpace(string(arg0))
	if trimmed == "" {
		return ""
	}
	base := filepath.Base(trimmed)
	if base == "." || base == string(filepath.Separator) {
		return ""
	}
	return base
}

func readPSExecNames(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ps", "-eo", "comm=")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parsePSCommOutput(string(out)), nil
}

func parsePSCommOutput(output string) []string {
	names := make([]string, 0)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// macOS ps prints the full executable path for comm=; Linux prints the
		// basename. Taking filepath.Base handles both without reading arguments.
		base := filepath.Base(line)
		if base == "." || base == string(filepath.Separator) {
			continue
		}
		names = append(names, base)
	}
	return names
}

func matchProcessNames(names []string) []DetectionResult {
	var mythic, sliver, havoc bool
	for _, name := range names {
		switch name {
		case "mythic_server", "mythic-cli":
			mythic = true
		case "sliver-server":
			sliver = true
		case "havoc-server", "havocs-server":
			havoc = true
		}
	}

	results := make([]DetectionResult, 0)
	if mythic {
		results = append(results, DetectionResult{
			Name: "mythic", Type: provider.TypeMythic,
			Running: true, Confidence: 0.85,
		})
	}
	if sliver {
		results = append(results, DetectionResult{
			Name: "sliver", Type: provider.TypeSliver,
			Running: true, Confidence: 0.85,
		})
	}
	if havoc {
		results = append(results, DetectionResult{
			Name: "havoc", Type: provider.TypeHavoc,
			Running: true, Confidence: 0.85,
		})
	}
	return results
}

// checkExecProviders scans the active providers directory for *.yaml exec configs
// and checks tracked process-group liveness when a pid record exists.
// Returns an empty (non-nil) slice when the providers directory does not exist
// or holds no YAML configs — a missing directory is "nothing found", not a failure.
func (r *Runner) checkExecProviders() []DetectionResult {
	provDir := r.providersDir
	if provDir == "" {
		provDir = filepath.Join(r.homeDir, ".c4", "providers")
	}
	entries, err := os.ReadDir(provDir)
	if err != nil {
		return make([]DetectionResult, 0)
	}

	results := make([]DetectionResult, 0)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		yamlPath := filepath.Join(provDir, e.Name())
		name := strings.TrimSuffix(e.Name(), ".yaml")
		running := false
		if cfg, loadErr := execprovider.Load(yamlPath); loadErr == nil {
			if cfg.Name != "" {
				name = cfg.Name
			}
			if _, state, stErr := execprovider.New(*cfg).TrackedState(); stErr == nil && state == "live" {
				running = true
			}
		}
		results = append(results, DetectionResult{
			Name: name, Type: provider.TypeExec,
			Path:    yamlPath,
			Running: running, Confidence: 1.0,
		})
	}
	return results
}

// hasFile checks if a file exists in a directory.
func hasFile(dir, filename string) bool {
	info, err := os.Stat(filepath.Join(dir, filename))
	return err == nil && !info.IsDir()
}
