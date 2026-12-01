// Package execprovider implements a generic C2 provider that wraps external shell commands.
// Each instance is configured via a YAML file in ~/.c4/providers/<name>.yaml.
package execprovider

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
	"gopkg.in/yaml.v3"
)

// HealthConfig describes how to check liveness of the C2 process.
type HealthConfig struct {
	HTTP string `yaml:"http"` // HTTP(S) URL to GET
	Cmd  string `yaml:"cmd"`  // shell command to run (exit 0 = healthy)
}

// ExecConfig is the top-level YAML structure for an exec provider.
type ExecConfig struct {
	Type     string       `yaml:"type"`
	Name     string       `yaml:"name"`
	StartCmd string       `yaml:"start"`
	StopCmd  string       `yaml:"stop"`
	Health   HealthConfig `yaml:"health"`
	LogPath  string       `yaml:"log_path"`
	Timeout  int          `yaml:"timeout"` // seconds

	// Path is the YAML file this config was loaded from; it locates the
	// provider's pid and log state files. Not settable in YAML.
	Path string `yaml:"-"`
}

// Provider implements provider.Provider by wrapping external commands.
type Provider struct {
	name   string
	cfg    ExecConfig
	health provider.HealthCheckResult
}

// New creates a new exec provider from a parsed config.
func New(cfg ExecConfig) *Provider {
	return &Provider{name: cfg.Name, cfg: cfg}
}

// Type returns the provider type (Exec).
func (p *Provider) Type() provider.Type {
	return provider.TypeExec
}

// Name returns the provider instance name.
func (p *Provider) Name() string {
	return p.name
}

// Load reads a YAML file and returns an ExecConfig.
func Load(path string) (*ExecConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var cfg ExecConfig
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if cfg.Type != "exec" {
		return nil, fmt.Errorf("%s: type must be \"exec\", got %q", path, cfg.Type)
	}
	if cfg.Name == "" {
		return nil, fmt.Errorf("%s: name is required", path)
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30
	}
	cfg.Path = path
	return &cfg, nil
}

// LoadDir scans a directory for *.yaml files and loads each as an exec config.
// Returns all successfully loaded configs along with any errors encountered.
func LoadDir(dir string) ([]ExecConfig, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read dir %s: %w", dir, err)
	}

	var configs []ExecConfig
	var errs []error
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		cfg, err := Load(filepath.Join(dir, e.Name()))
		if err != nil {
			errs = append(errs, fmt.Errorf("loading %s: %w", e.Name(), err))
			continue
		}
		configs = append(configs, *cfg)
	}

	if len(errs) > 0 {
		// Return partial results with combined error
		msg := make([]string, len(errs))
		for i, e := range errs {
			msg[i] = e.Error()
		}
		return configs, fmt.Errorf("errors loading providers: %s", strings.Join(msg, "; "))
	}
	return configs, nil
}

// Connect validates that the configured start command binary exists.
func (p *Provider) Connect(_ context.Context) error {
	if p.cfg.StartCmd == "" {
		return fmt.Errorf("%s: start command is empty", p.name)
	}
	binary := strings.Fields(p.cfg.StartCmd)[0]
	if _, err := exec.LookPath(binary); err != nil {
		return fmt.Errorf("%s: start command %q not found in PATH: %w", p.name, binary, err)
	}
	return nil
}

// Disconnect is a no-op for exec providers.
func (p *Provider) Disconnect(_ context.Context) error {
	return nil
}

// stateDir returns the directory holding this provider's pid and default log
// files: alongside its YAML config, or ~/.c4/providers when unknown.
func (p *Provider) stateDir() (string, error) {
	if p.cfg.Path != "" {
		return filepath.Dir(p.cfg.Path), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("unable to determine home directory: %w", err)
	}
	return filepath.Join(home, ".c4", "providers"), nil
}

func (p *Provider) pidPath() (string, error) {
	dir, err := p.stateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, p.name+".pid"), nil
}

func (p *Provider) logPath() (string, error) {
	if p.cfg.LogPath != "" {
		return config.ExpandPath(p.cfg.LogPath)
	}
	dir, err := p.stateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, p.name+".log"), nil
}

// earlyExitWindow is how long Deploy waits for the start command to exit
// before declaring it successfully detached.
const earlyExitWindow = 500 * time.Millisecond

// Deploy starts the configured start command detached: it runs in its own
// process group with output appended to the provider's log file, and its
// process group id is recorded in a pid file so Destroy can kill the whole
// group. The command is not tied to c4's lifetime or context.
func (p *Provider) Deploy(_ context.Context) error {
	if p.cfg.StartCmd == "" {
		return fmt.Errorf("%s: start command is empty", p.name)
	}

	logPath, err := p.logPath()
	if err != nil {
		return err
	}
	if dir := filepath.Dir(logPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("%s: create log directory: %w", p.name, err)
		}
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("%s: open log file %q: %w", p.name, logPath, err)
	}
	defer logFile.Close()

	cmd := exec.Command("sh", "-c", p.cfg.StartCmd)
	cmd.Stdin = nil
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	detachCommand(cmd)

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s start failed: %w", p.name, err)
	}

	// Reap the child whenever it exits so it never becomes a zombie, even
	// when c4 outlives it (e.g. in tests).
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%s start command exited with error (see %s): %w", p.name, logPath, err)
		}
		// Exited cleanly within the window: the start command daemonized
		// itself (e.g. systemctl start), so there is no process group to
		// record; teardown is the stop command's job.
		return nil
	case <-time.After(earlyExitWindow):
	}

	pidPath, err := p.pidPath()
	if err != nil {
		return err
	}
	// With Setpgid the child's pid is also its process group id.
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0o600); err != nil {
		return fmt.Errorf("%s: record pid file %q: %w", p.name, pidPath, err)
	}
	return nil
}

// Destroy runs the configured stop command (the provider's own graceful
// teardown) and then kills the whole process group recorded at deploy time,
// so children of the start command cannot be orphaned.
func (p *Provider) Destroy(ctx context.Context) error {
	stopped := false
	var stopErr error

	if p.cfg.StopCmd != "" {
		timeout := time.Duration(p.cfg.Timeout) * time.Second
		sctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		cmd := exec.CommandContext(sctx, "sh", "-c", p.cfg.StopCmd)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr

		// A failing stop command must not skip process-group cleanup below:
		// the detached start process would keep running untracked.
		if err := cmd.Run(); err != nil {
			stopErr = fmt.Errorf("%s stop failed: %w", p.name, err)
		} else {
			stopped = true
		}
	}

	pidPath, err := p.pidPath()
	if err != nil {
		return err
	}
	data, readErr := os.ReadFile(pidPath)
	if readErr != nil && !os.IsNotExist(readErr) {
		return fmt.Errorf("%s: read pid file: %w", p.name, readErr)
	}
	if readErr == nil {
		if pgid, convErr := strconv.Atoi(strings.TrimSpace(string(data))); convErr == nil {
			p.killGroup(pgid)
		}
		if err := os.Remove(pidPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("%s: remove pid file: %w", p.name, err)
		}
		stopped = true
	}

	if stopErr != nil {
		return stopErr
	}
	if !stopped {
		return fmt.Errorf("%s: nothing to destroy (no stop command configured and no running process recorded)", p.name)
	}
	return nil
}

// killGroup terminates the process group recorded at deploy time: SIGTERM,
// a grace period, then SIGKILL. A stale pid file (group already gone) is not
// an error. The pid file stores only the pgid; if the group exited and its id
// was recycled by an unrelated process group, that group would be signalled —
// accepted risk for a local operator tool, revisit if providers run untrusted
// start commands.
func (p *Provider) killGroup(pgid int) {
	if !groupExists(pgid) {
		return
	}
	_ = terminateGroup(pgid)

	grace := time.Duration(p.cfg.Timeout) * time.Second
	if grace > 5*time.Second {
		grace = 5 * time.Second
	}
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		if !groupExists(pgid) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	if groupExists(pgid) {
		_ = killGroup(pgid)
	}
}

// Health checks whether the C2 process is alive.
func (p *Provider) Health(ctx context.Context) (*provider.HealthCheckResult, error) {
	// Prefer HTTP health check
	if p.cfg.Health.HTTP != "" {
		return p.httpHealth(ctx)
	}
	// Fallback to command-based health check
	if p.cfg.Health.Cmd != "" {
		return p.cmdHealth(ctx)
	}
	return &provider.HealthCheckResult{
		Healthy:   false,
		Message:   "no health check configured (set health.http or health.cmd)",
		Timestamp: time.Now(),
	}, nil
}

func (p *Provider) httpHealth(ctx context.Context) (*provider.HealthCheckResult, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.Health.HTTP, nil)
	if err != nil {
		return &provider.HealthCheckResult{
			Healthy: false, Message: fmt.Sprintf("bad health URL: %s", err.Error()),
			Timestamp: time.Now(),
		}, nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return &provider.HealthCheckResult{
			Healthy: false, Message: fmt.Sprintf("health check failed: %s", err.Error()),
			Timestamp: time.Now(),
		}, nil
	}
	resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		return &provider.HealthCheckResult{
			Healthy: true, Message: fmt.Sprintf("HTTP %d from %s", resp.StatusCode, p.cfg.Health.HTTP),
			Timestamp: time.Now(),
		}, nil
	}
	return &provider.HealthCheckResult{
		Healthy: false, Message: fmt.Sprintf("unexpected HTTP %d from %s", resp.StatusCode, p.cfg.Health.HTTP),
		Timestamp: time.Now(),
	}, nil
}

func (p *Provider) cmdHealth(ctx context.Context) (*provider.HealthCheckResult, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", p.cfg.Health.Cmd)
	if err := cmd.Run(); err != nil {
		return &provider.HealthCheckResult{
			Healthy: false, Message: fmt.Sprintf("health command exited non-zero: %s", err.Error()),
			Timestamp: time.Now(),
		}, nil
	}
	return &provider.HealthCheckResult{
		Healthy: true, Message: "health command succeeded",
		Timestamp: time.Now(),
	}, nil
}

// Stubs for unsupported operations.

func (p *Provider) Listeners(_ context.Context) ([]provider.Listener, error) {
	return []provider.Listener{}, fmt.Errorf("listeners not supported for exec providers")
}
func (p *Provider) StartListener(_ context.Context, _ provider.Listener) (*provider.Listener, error) {
	return nil, fmt.Errorf("start-listener not supported for exec providers")
}
func (p *Provider) StopListener(_ context.Context, _ string) error {
	return fmt.Errorf("stop-listener not supported for exec providers")
}
func (p *Provider) Callbacks(_ context.Context) ([]provider.Callback, error) {
	return []provider.Callback{}, fmt.Errorf("callbacks not supported for exec providers")
}
func (p *Provider) Payloads(_ context.Context) ([]provider.Payload, error) {
	return []provider.Payload{}, fmt.Errorf("payloads not supported for exec providers")
}
func (p *Provider) GeneratePayload(_ context.Context, _ map[string]any) (*provider.Payload, error) {
	return nil, fmt.Errorf("generate-payload not supported for exec providers")
}

// Ensure Provider implements provider.Provider.
var _ provider.Provider = (*Provider)(nil)
