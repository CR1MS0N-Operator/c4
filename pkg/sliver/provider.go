package sliver

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/execprovider"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
)

const (
	// DefaultName is the Sliver instance managed by the [sliver] config section.
	DefaultName = "sliver"
)

// Provider manages a local sliver-server daemon through c4's tracked process
// lifecycle. Sliver is process-managed rather than Compose-managed because its
// supported daemon mode is the sliver-server binary and SLIVER_ROOT_DIR gives
// each c4 instance an isolated application root.
type Provider struct {
	name           string
	cfg            config.SliverConfig
	configuredRoot string
	deriveLog      bool
}

// InstanceConfig derives a config for one named instance. The default instance
// uses root_dir directly. Custom instances use a disjoint sibling directory
// formed by suffixing the instance name, so purging the default instance can
// never recursively remove a named instance.
func InstanceConfig(base config.SliverConfig, name string) config.SliverConfig {
	if name != "" && name != DefaultName {
		base.RootDir = strings.TrimRight(base.RootDir, string(filepath.Separator)) + "-" + name
		base.LogPath = ""
	}
	return base
}

// ValidateInstanceName rejects names that could escape the configured root or
// collide with supervisor state for a different instance.
func ValidateInstanceName(name string) error {
	if name == "" || len(name) > 63 {
		return fmt.Errorf("instance name must be 1-63 characters")
	}
	for i, r := range name {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			i > 0 && (r == '.' || r == '_' || r == '-')
		if !ok {
			return fmt.Errorf("instance name %q must contain only letters, digits, '.', '_' or '-' and start with a letter or digit", name)
		}
	}
	return nil
}

func NewProvider(name string, cfg config.SliverConfig) *Provider {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30
	}
	deriveLog := cfg.LogPath == ""
	if deriveLog && cfg.RootDir != "" {
		cfg.LogPath = filepath.Join(cfg.RootDir, name+".log")
	}
	return &Provider{name: name, cfg: cfg, configuredRoot: cfg.RootDir, deriveLog: deriveLog}
}

func (p *Provider) Type() provider.Type { return provider.TypeSliver }
func (p *Provider) Name() string        { return p.name }
func (p *Provider) RootDir() string     { return p.cfg.RootDir }
func (p *Provider) LogPath() string     { return p.cfg.LogPath }

// Endpoint is the configured multiplayer listener address.
func (p *Provider) Endpoint() string {
	return net.JoinHostPort(p.cfg.Host, strconv.Itoa(p.cfg.Port))
}

// Connect validates that a usable sliver-server exists. Process verification is
// deferred to execprovider's tracked process-group checks.
func (p *Provider) Connect(context.Context) error {
	if err := p.validateConfig(); err != nil {
		return err
	}
	if _, err := exec.LookPath(p.cfg.BinaryPath); err != nil {
		return fmt.Errorf("sliver-server binary %q not found or not executable: %w", p.cfg.BinaryPath, err)
	}
	return nil
}

func (p *Provider) Disconnect(context.Context) error { return nil }

// Deploy starts sliver-server daemon detached and records its verified process
// group under the instance root.
func (p *Provider) Deploy(ctx context.Context) error {
	if err := p.Connect(ctx); err != nil {
		return err
	}
	if err := os.MkdirAll(p.cfg.RootDir, config.DirMode); err != nil {
		return fmt.Errorf("create Sliver root %q: %w", p.cfg.RootDir, err)
	}
	if err := p.supervisor().Deploy(ctx); err != nil {
		return fmt.Errorf("deploy Sliver %q: %w", p.name, err)
	}
	return nil
}

// Destroy stops the managed daemon. Instance data is intentionally left in
// place; the CLI owns the separately-confirmed purge.
func (p *Provider) Destroy(ctx context.Context) error {
	if _, state, err := p.TrackedState(); err != nil {
		return fmt.Errorf("inspect Sliver %q process state: %w", p.name, err)
	} else if state == "unverifiable" {
		return fmt.Errorf("Sliver %q has an unverifiable process group; refusing to destroy", p.name)
	} else if state == "absent" {
		return nil
	}
	if err := p.supervisor().Destroy(ctx); err != nil {
		return fmt.Errorf("destroy Sliver %q: %w", p.name, err)
	}
	return nil
}

// Stop stops only the tracked c4-launched daemon.
func (p *Provider) Stop(ctx context.Context) error {
	if _, state, err := p.TrackedState(); err != nil {
		return fmt.Errorf("inspect Sliver %q process state: %w", p.name, err)
	} else if state == "absent" {
		return fmt.Errorf("Sliver %q is not running", p.name)
	} else if state == "unverifiable" {
		return fmt.Errorf("Sliver %q has an unverifiable process group; refusing to stop it", p.name)
	}
	if err := p.supervisor().Destroy(ctx); err != nil {
		return fmt.Errorf("stop Sliver %q: %w", p.name, err)
	}
	return nil
}

func (p *Provider) Health(ctx context.Context) (*provider.HealthCheckResult, error) {
	if err := p.validateDaemonConfig(); err != nil {
		return &provider.HealthCheckResult{Healthy: false, Message: err.Error()}, nil
	}
	_, state, err := p.TrackedState()
	if err != nil {
		return &provider.HealthCheckResult{Healthy: false, Message: fmt.Sprintf("invalid process state: %v", err)}, nil
	}

	if p.directListener() {
		if err := p.probeListener(ctx); err == nil {
			message := "multiplayer listener reachable"
			if state != "live" {
				message += " (daemon is not managed by this c4 instance)"
			}
			return &provider.HealthCheckResult{Healthy: true, Message: message}, nil
		}
	}

	switch state {
	case "live":
		if !p.directListener() {
			return &provider.HealthCheckResult{Healthy: true, Message: "daemon process running; listener mode cannot be TCP-probed"}, nil
		}
		return &provider.HealthCheckResult{Healthy: false, Message: "daemon process running; multiplayer listener not reachable yet"}, nil
	case "stale":
		return &provider.HealthCheckResult{Healthy: false, Message: "stale process record"}, nil
	case "unverifiable":
		return &provider.HealthCheckResult{Healthy: false, Message: "process group identity cannot be verified"}, nil
	default:
		if !p.directListener() {
			return &provider.HealthCheckResult{Healthy: false, Message: "daemon not running; listener mode cannot be TCP-probed"}, nil
		}
		return &provider.HealthCheckResult{Healthy: false, Message: "daemon not running"}, nil
	}
}

func (p *Provider) Listeners(context.Context) ([]provider.Listener, error) {
	return nil, fmt.Errorf("listener enumeration is not supported for Sliver")
}

func (p *Provider) StartListener(context.Context, provider.Listener) (*provider.Listener, error) {
	return nil, fmt.Errorf("listener management is not supported for Sliver")
}

func (p *Provider) StopListener(context.Context, string) error {
	return fmt.Errorf("listener management is not supported for Sliver")
}

func (p *Provider) Callbacks(context.Context) ([]provider.Callback, error) {
	return nil, fmt.Errorf("callback enumeration is not supported for Sliver")
}

func (p *Provider) Payloads(context.Context) ([]provider.Payload, error) {
	return nil, fmt.Errorf("payload enumeration is not supported for Sliver")
}

func (p *Provider) GeneratePayload(context.Context, map[string]any) (*provider.Payload, error) {
	return nil, fmt.Errorf("payload generation is not supported for Sliver")
}

// TrackedState reports absent, stale, live or unverifiable for the c4-managed
// process group. It intentionally does not claim unrelated sliver-server
// processes as managed.
func (p *Provider) TrackedState() (int, string, error) {
	if err := p.validateDaemonConfig(); err != nil {
		return 0, "", err
	}
	return p.supervisor().TrackedGroup()
}

// RootHasData reports whether the instance root contains anything to purge.
func (p *Provider) RootHasData() (bool, error) {
	if err := p.validateDaemonConfig(); err != nil {
		return false, err
	}
	entries, err := os.ReadDir(p.cfg.RootDir)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return len(entries) > 0, nil
}

// RootInUse reports whether any live process advertises this root through
// SLIVER_ROOT_DIR. On platforms where process environments cannot be inspected
// it fails closed so a purge is never inferred from an absent managed process.
func (p *Provider) RootInUse() (bool, error) {
	if err := p.validateDaemonConfig(); err != nil {
		return false, err
	}
	return rootInUse(p.cfg.RootDir)
}

func (p *Provider) supervisor() *execprovider.Provider {
	return execprovider.New(execprovider.ExecConfig{
		Type:     "exec",
		Name:     p.name,
		StartCmd: p.startCommand(),
		LogPath:  p.cfg.LogPath,
		Timeout:  p.cfg.Timeout,
		Path:     filepath.Join(p.cfg.RootDir, ".c4-sliver-provider.yaml"),
	})
}

func (p *Provider) startCommand() string {
	parts := []string{
		"SLIVER_ROOT_DIR=" + shellQuote(p.cfg.RootDir),
		shellQuote(p.cfg.BinaryPath), "daemon",
	}
	if p.cfg.Host != "" {
		parts = append(parts, "--lhost", shellQuote(p.cfg.Host))
	}
	if p.cfg.Port != 0 {
		parts = append(parts, "--lport", strconv.Itoa(p.cfg.Port))
	}
	if p.cfg.Tailscale {
		parts = append(parts, "--tailscale")
	}
	if p.cfg.EnableWG {
		parts = append(parts, "--enable-wg")
	}
	return strings.Join(parts, " ")
}

func (p *Provider) validateConfig() error {
	if err := p.validateDaemonConfig(); err != nil {
		return err
	}
	if strings.TrimSpace(p.cfg.BinaryPath) == "" {
		return fmt.Errorf("sliver.binary_path must be set")
	}
	if filepath.Base(p.cfg.BinaryPath) != p.cfg.BinaryPath && !filepath.IsAbs(p.cfg.BinaryPath) {
		return fmt.Errorf("sliver.binary_path %q must be an executable name on PATH or an absolute path", p.cfg.BinaryPath)
	}
	return nil
}

func (p *Provider) validateDaemonConfig() error {
	if err := ValidateInstanceName(p.name); err != nil {
		return err
	}
	if p.cfg.Port <= 0 || p.cfg.Port > 65535 {
		return fmt.Errorf("sliver.port must be between 1 and 65535")
	}
	if p.cfg.RootDir == "" {
		return fmt.Errorf("sliver.root_dir must be set")
	}
	if !filepath.IsAbs(p.cfg.RootDir) {
		return fmt.Errorf("sliver.root_dir %q must be an absolute path (use ~/ for the user's home)", p.cfg.RootDir)
	}
	configuredRoot := p.configuredRoot
	if configuredRoot == "" {
		configuredRoot = p.cfg.RootDir
	}
	resolvedRoot, err := resolveFilesystemPath(configuredRoot)
	if err != nil {
		return fmt.Errorf("resolve sliver.root_dir %q: %w", configuredRoot, err)
	}
	if p.name != DefaultName {
		parent, err := resolveFilesystemPath(parentPath(configuredRoot))
		if err != nil {
			return fmt.Errorf("resolve parent of named Sliver root %q: %w", configuredRoot, err)
		}
		if expected := filepath.Join(parent, filepath.Base(configuredRoot)); resolvedRoot != expected {
			return fmt.Errorf("named Sliver root %q resolves outside its expected instance directory %q", configuredRoot, expected)
		}
	}
	p.cfg.RootDir = resolvedRoot
	if p.deriveLog {
		p.cfg.LogPath = filepath.Join(p.cfg.RootDir, p.name+".log")
	}
	if unsafeRootDir(p.cfg.RootDir) {
		return fmt.Errorf("sliver.root_dir %q is too broad to manage safely; choose an instance-specific subdirectory", p.cfg.RootDir)
	}
	if p.cfg.Tailscale && p.cfg.EnableWG {
		return fmt.Errorf("sliver.tailscale and sliver.enable_wg cannot both be enabled")
	}
	return nil
}

func (p *Provider) directListener() bool {
	return !p.cfg.Tailscale && !p.cfg.EnableWG
}

func (p *Provider) probeListener(ctx context.Context) error {
	host := p.cfg.Host
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "127.0.0.1"
	}
	dialer := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(p.cfg.Port)))
	if err != nil {
		return err
	}
	return conn.Close()
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

// unsafeRootDir rejects locations whose recursive deletion could destroy the
// operator's machine state rather than one Sliver instance. The comparisons
// use the live user's home and temp directory rather than fixed machine paths.
func unsafeRootDir(path string) bool {
	clean := filepath.Clean(path)
	if filepath.Dir(clean) == clean {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && samePath(clean, home) {
		return true
	}
	if temp := os.TempDir(); temp != "" && samePath(clean, temp) {
		return true
	}
	return false
}

// parentPath returns the lexical parent without cleaning away a ".." element.
// Cleaning first is not equivalent on a path such as link/../x when link is a
// symlink: the filesystem follows link before interpreting the parent traversal.
func parentPath(path string) string {
	trimmed := strings.TrimRight(path, string(filepath.Separator))
	dir, _ := filepath.Split(trimmed)
	dir = strings.TrimRight(dir, string(filepath.Separator))
	if dir != "" {
		return dir
	}
	if strings.HasPrefix(trimmed, string(filepath.Separator)) {
		return string(filepath.Separator)
	}
	return "."
}

// resolveFilesystemPath resolves symlinks in the same order as the kernel,
// including path components that do not exist yet. Evaluating the whole path
// first and falling back to lexical cleaning would mishandle a symlink followed
// by ".." (filepath.Clean collapses those elements before the filesystem would).
func resolveFilesystemPath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return filepath.Abs(resolved)
	}
	if !os.IsNotExist(err) {
		return "", err
	}

	trimmed := strings.TrimRight(path, string(filepath.Separator))
	if trimmed == "" {
		return filepath.Abs(path)
	}
	_, file := filepath.Split(trimmed)
	if file == "" {
		return "", fmt.Errorf("invalid path %q", path)
	}
	resolvedDir, err := resolveFilesystemPath(parentPath(trimmed))
	if err != nil {
		return "", err
	}
	return filepath.Join(resolvedDir, file), nil
}

func samePath(a, b string) bool {
	resolve := func(path string) string {
		resolved, err := resolveFilesystemPath(path)
		if err != nil {
			abs, absErr := filepath.Abs(path)
			if absErr != nil {
				return filepath.Clean(path)
			}
			return filepath.Clean(abs)
		}
		return filepath.Clean(resolved)
	}
	return resolve(a) == resolve(b)
}

// samePathOrDescendant reports whether candidate is root or inside it. Purge
// protection must cover a daemon configured for a subdirectory as well as the
// exact instance root because recursive deletion would remove either one.
func samePathOrDescendant(candidate, root string) bool {
	resolve := func(path string) string {
		resolved, err := resolveFilesystemPath(path)
		if err != nil {
			return ""
		}
		return filepath.Clean(resolved)
	}
	candidate = resolve(candidate)
	root = resolve(root)
	if candidate == "" || root == "" {
		return false
	}
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

var _ provider.Provider = (*Provider)(nil)
