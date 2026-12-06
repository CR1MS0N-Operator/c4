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
	baseRoot       string
	deriveLog      bool
}

// InstanceConfig derives a config for one named instance. The default instance
// uses root_dir directly. Custom instances use a disjoint sibling directory
// formed by suffixing the instance name, so purging the default instance can
// never recursively remove a named instance.
func InstanceConfig(base config.SliverConfig, name string) config.SliverConfig {
	cfg, _ := InstanceConfigWithBase(base, name)
	return cfg
}

// InstanceConfigWithBase is InstanceConfig plus the canonical default root used
// as the containment boundary for the named instance. Resolving the base before
// derivation keeps terminal "." elements and symlinks from nesting one instance
// inside another.
func InstanceConfigWithBase(base config.SliverConfig, name string) (config.SliverConfig, string) {
	baseRoot := base.RootDir
	if filepath.IsAbs(base.RootDir) {
		if resolved, err := resolveFilesystemPath(base.RootDir); err == nil {
			baseRoot = resolved
		}
	}
	if name != "" && name != DefaultName {
		base.RootDir = strings.TrimRight(baseRoot, string(filepath.Separator)) + "-" + name
		base.LogPath = ""
	}
	return base, baseRoot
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

func NewProvider(name string, cfg config.SliverConfig, baseRoots ...string) *Provider {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30
	}
	deriveLog := cfg.LogPath == ""
	if deriveLog && cfg.RootDir != "" {
		cfg.LogPath = filepath.Join(cfg.RootDir, name+".log")
	}
	p := &Provider{name: name, cfg: cfg, configuredRoot: cfg.RootDir, deriveLog: deriveLog}
	if len(baseRoots) > 0 {
		p.baseRoot = baseRoots[0]
	}
	return p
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

	listenerReachable := false
	if p.directListener() {
		if err := p.probeListener(ctx); err == nil {
			listenerReachable = true
			if state == "live" {
				return &provider.HealthCheckResult{Healthy: true, Message: "multiplayer listener reachable"}, nil
			}
			// The default row retains visibility into an unmanaged daemon using
			// the configured endpoint. A named row must not borrow that result:
			// instances share host/port by default, so reachability alone does not
			// prove that the requested instance is running.
			if p.name == DefaultName {
				return &provider.HealthCheckResult{Healthy: true, Message: "multiplayer listener reachable (daemon is not managed by this c4 instance)"}, nil
			}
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
		if listenerReachable {
			return &provider.HealthCheckResult{Healthy: false, Message: "daemon not running; reachable listener belongs to another instance"}, nil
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
	if err := p.validateInstanceConfig(); err != nil {
		return 0, "", err
	}
	return p.supervisor().TrackedGroup()
}

// RootHasData reports whether the instance root contains anything to purge.
func (p *Provider) RootHasData() (bool, error) {
	if err := p.validateInstanceConfig(); err != nil {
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
	if err := p.validateInstanceConfig(); err != nil {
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

func (p *Provider) validateInstanceConfig() error {
	if err := ValidateInstanceName(p.name); err != nil {
		return err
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
		if p.baseRoot != "" {
			canonicalBase, err := resolveFilesystemPath(p.baseRoot)
			if err != nil {
				return fmt.Errorf("resolve default Sliver root %q: %w", p.baseRoot, err)
			}
			if samePathOrDescendant(resolvedRoot, canonicalBase) || samePathOrDescendant(canonicalBase, resolvedRoot) {
				return fmt.Errorf("named Sliver root %q overlaps default root %q", resolvedRoot, canonicalBase)
			}
		}
	}
	if info, err := os.Lstat(resolvedRoot); err == nil && !info.IsDir() {
		return fmt.Errorf("sliver.root_dir %q is not a directory", resolvedRoot)
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("inspect sliver.root_dir %q: %w", resolvedRoot, err)
	}
	p.cfg.RootDir = resolvedRoot
	if p.deriveLog {
		p.cfg.LogPath = filepath.Join(p.cfg.RootDir, p.name+".log")
	}
	if unsafeRootDir(p.cfg.RootDir) {
		return fmt.Errorf("sliver.root_dir %q is too broad to manage safely; choose an instance-specific subdirectory", p.cfg.RootDir)
	}
	return nil
}

// validateDaemonConfig adds launch- and listener-specific validation. Process
// tracking, stop, destroy, and root inspection intentionally use only
// validateInstanceConfig so a later listener-edit mistake cannot strand a
// running daemon.
func (p *Provider) validateDaemonConfig() error {
	if err := p.validateInstanceConfig(); err != nil {
		return err
	}
	if p.cfg.Port <= 0 || p.cfg.Port > 65535 {
		return fmt.Errorf("sliver.port must be between 1 and 65535")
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
// including path components that do not exist yet. Lexical cleaning is not
// equivalent for a symlink followed by "..", and a dangling symlink is not a
// verified ancestor: either failure is rejected instead of guessing a fallback.
func resolveFilesystemPath(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("path must not be empty")
	}
	if !filepath.IsAbs(path) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return "", err
		}
		path = abs
	}
	resolved, err := resolveAbsoluteFilesystemPath(path, 0)
	if err != nil {
		return "", err
	}
	return resolved.path, nil
}

type resolvedFilesystemPath struct {
	path    string
	missing bool
}

func resolveAbsoluteFilesystemPath(path string, linksWalked int) (resolvedFilesystemPath, error) {
	root, components := splitAbsolutePath(path)
	return resolvePathComponents(root, components, linksWalked)
}

func splitAbsolutePath(path string) (string, []string) {
	volume := filepath.VolumeName(path)
	rest := strings.TrimPrefix(path, volume)
	root := volume
	if strings.HasPrefix(rest, string(filepath.Separator)) {
		root += string(filepath.Separator)
		rest = strings.TrimLeft(rest, string(filepath.Separator))
	}
	var components []string
	for _, component := range strings.Split(rest, string(filepath.Separator)) {
		if component == "" || component == "." {
			continue
		}
		components = append(components, component)
	}
	return root, components
}

func joinRawPath(dir, element string) string {
	if dir == "" || strings.HasSuffix(dir, string(filepath.Separator)) {
		return dir + element
	}
	return dir + string(filepath.Separator) + element
}

func resolvePathComponents(current string, components []string, linksWalked int) (resolvedFilesystemPath, error) {
	if linksWalked > 255 {
		return resolvedFilesystemPath{}, fmt.Errorf("too many symlinks resolving path")
	}
	if len(components) == 0 {
		return resolvedFilesystemPath{path: filepath.Clean(current)}, nil
	}

	component := components[0]
	remaining := components[1:]
	if component == ".." {
		if parent := filepath.Dir(current); parent != current {
			current = parent
		}
		return resolvePathComponents(current, remaining, linksWalked)
	}

	next := joinRawPath(current, component)
	info, err := os.Lstat(next)
	if err != nil {
		if !os.IsNotExist(err) {
			return resolvedFilesystemPath{}, err
		}
		for _, later := range remaining {
			if later == ".." {
				return resolvedFilesystemPath{}, fmt.Errorf("cannot traverse %q through missing component %q", later, next)
			}
		}
		missing := next
		for _, later := range remaining {
			missing = joinRawPath(missing, later)
		}
		return resolvedFilesystemPath{path: filepath.Clean(missing), missing: true}, nil
	}

	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(next)
		if err != nil {
			return resolvedFilesystemPath{}, err
		}
		targetPath := target
		if !filepath.IsAbs(targetPath) {
			targetPath = joinRawPath(current, targetPath)
		}
		resolvedTarget, err := resolveAbsoluteFilesystemPath(targetPath, linksWalked+1)
		if err != nil {
			return resolvedFilesystemPath{}, err
		}
		if resolvedTarget.missing {
			return resolvedFilesystemPath{}, fmt.Errorf("symlink %q points to unavailable path %q", next, target)
		}
		if len(remaining) > 0 {
			info, err := os.Lstat(resolvedTarget.path)
			if err != nil {
				return resolvedFilesystemPath{}, err
			}
			if !info.IsDir() {
				return resolvedFilesystemPath{}, fmt.Errorf("symlink %q points to non-directory %q", next, resolvedTarget.path)
			}
		}
		return resolvePathComponents(resolvedTarget.path, remaining, linksWalked+1)
	}

	if !info.IsDir() && len(remaining) > 0 {
		return resolvedFilesystemPath{}, fmt.Errorf("path component %q is not a directory", next)
	}
	return resolvePathComponents(next, remaining, linksWalked)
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
