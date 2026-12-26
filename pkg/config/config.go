// Package config manages C4 configuration loading, saving, and initialization.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CR1MS0N-Operator/c4/pkg/provider"
	"github.com/spf13/viper"
)

const (
	// FileMode is the mode of the config file; it holds the Hasura admin secret.
	FileMode os.FileMode = 0o600
	// DirMode is the mode of directories c4 creates for its config.
	DirMode os.FileMode = 0o700

	// EnvMythicHasuraSecretFile names a private (0600/0400) regular file holding
	// the Mythic Hasura admin secret. Preferred over EnvMythicHasuraSecret.
	EnvMythicHasuraSecretFile = "C4_MYTHIC_HASURA_SECRET_FILE"
	// EnvMythicHasuraSecret holds an environment-variable override for the Mythic
	// Hasura admin secret when EnvMythicHasuraSecretFile is unset.
	EnvMythicHasuraSecret = "C4_MYTHIC_HASURA_SECRET"

	maxSecretFileBytes = 4096
)

// Config is the top-level C4 configuration structure.
type Config struct {
	Defaults DefaultsConfig `mapstructure:"defaults"`
	Mythic   C2Config       `mapstructure:"mythic"`
	Adaptix  AdaptixConfig  `mapstructure:"adaptix"`
	Sliver   SliverConfig   `mapstructure:"sliver"`
	Docker   DockerConfig   `mapstructure:"docker"`
}

// DefaultsConfig contains default settings applied across the CLI.
type DefaultsConfig struct {
	DataDir string `mapstructure:"data_dir"`
}

// C2Config contains connection details for a C2 provider.
type C2Config struct {
	Host         string `mapstructure:"host"`
	APIPort      int    `mapstructure:"api_port"`
	ServerPort   int    `mapstructure:"server_port"`
	HasuraSecret string `mapstructure:"hasura_secret"`
	SSL          bool   `mapstructure:"ssl"`
	LocalPath    string `mapstructure:"local_path"`
	DataDir      string `mapstructure:"data_dir"`
	Version      string `mapstructure:"version"`

	// CAFile and CertFingerprint trust a certificate the system store does
	// not (Mythic ships self-signed); InsecureSkipVerify disables the check.
	CAFile             string `mapstructure:"ca_file"`
	CertFingerprint    string `mapstructure:"cert_fingerprint"`
	InsecureSkipVerify bool   `mapstructure:"insecure_skip_verify"`
	// ServerPortFallback retries on server_port when api_port fails.
	ServerPortFallback bool `mapstructure:"server_port_fallback"`
}

// AdaptixConfig contains lifecycle settings for an AdaptixC2 source checkout.
// Adaptix keeps its generated server data inside that checkout, so there is
// deliberately no separate c4-owned data directory here.
type AdaptixConfig struct {
	LocalPath string `mapstructure:"local_path"`
}

// SliverConfig contains the local Sliver daemon lifecycle settings.
type SliverConfig struct {
	BinaryPath string `mapstructure:"binary_path"`
	Host       string `mapstructure:"host"`
	Port       int    `mapstructure:"port"`
	RootDir    string `mapstructure:"root_dir"`
	LogPath    string `mapstructure:"log_path"`
	Timeout    int    `mapstructure:"timeout"`
	Tailscale  bool   `mapstructure:"tailscale"`
	EnableWG   bool   `mapstructure:"enable_wg"`
}

// DockerConfig contains Docker daemon and compose directory settings.
type DockerConfig struct {
	Socket     string `mapstructure:"socket"`
	ComposeDir string `mapstructure:"compose_dir"`
}

// DefaultDockerSocket is the default Docker daemon socket as a DOCKER_HOST URL.
const DefaultDockerSocket = "unix:///var/run/docker.sock"

// DefaultConfig returns a Config populated with safe defaults.
func DefaultConfig() *Config {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	dataDir := ""
	if home != "" {
		dataDir = filepath.Join(home, ".c4", "data")
	}
	joinPath := func(base string, elems ...string) string {
		if base == "" {
			return ""
		}
		return filepath.Join(append([]string{base}, elems...)...)
	}
	return &Config{
		Defaults: DefaultsConfig{
			DataDir: dataDir,
		},
		Mythic: C2Config{
			Host:         "127.0.0.1",
			APIPort:      7443,
			ServerPort:   17443,
			HasuraSecret: "",
			SSL:          true,
			LocalPath:    joinPath(home, "Tools", "c2", "mythic"),
			DataDir:      joinPath(dataDir, "mythic"),
			Version:      "latest",
		},
		Adaptix: AdaptixConfig{
			LocalPath: joinPath(home, "Tools", "c2", "adaptix"),
		},
		Sliver: SliverConfig{
			BinaryPath: "sliver-server",
			Host:       "127.0.0.1",
			Port:       31337,
			RootDir:    joinPath(dataDir, "sliver"),
			LogPath:    joinPath(dataDir, "sliver", "sliver-server.log"),
			Timeout:    30,
		},
		Docker: DockerConfig{
			Socket:     DefaultDockerSocket,
			ComposeDir: joinPath(dataDir, "compose"),
		},
	}
}

// defaultConfigText is the content written when initializing a new config file.
const defaultConfigText = `# C4 (C2 Control Center) configuration file
# See https://github.com/CR1MS0N-Operator/c4 for documentation.

[defaults]
data_dir = "~/.c4/data"

[mythic]
host = "127.0.0.1"
api_port = 7443
server_port = 17443
hasura_secret = ""
ssl = true
# The server certificate is verified. Mythic ships a self-signed one, so trust
# it with exactly one of:
#   cert_fingerprint = "<SHA-256 fingerprint of the server certificate>"
#   ca_file = "/path/to/ca-or-server-cert.pem"
#   insecure_skip_verify = true   # no verification; exposes hasura_secret to interception
# server_port_fallback = true     # retry on server_port (same scheme) if api_port fails
local_path = "~/Tools/c2/mythic"
data_dir = "~/.c4/data/mythic"
version = "latest"

[adaptix]
# Directory containing an AdaptixC2 source checkout with its docker-compose.yml.
local_path = "~/Tools/c2/adaptix"

[sliver]
# binary_path may be an executable on PATH or an absolute path.
binary_path = "sliver-server"
# The multiplayer listener defaults to loopback so it is not exposed remotely.
host = "127.0.0.1"
port = 31337
# root_dir is passed to sliver-server as SLIVER_ROOT_DIR. Use an absolute path.
root_dir = "~/.c4/data/sliver"
log_path = "~/.c4/data/sliver/sliver-server.log"
timeout = 30
# tailscale = false
# enable_wg = false

[docker]
socket = "unix:///var/run/docker.sock"
compose_dir = "~/.c4/data/compose"
`

// Load reads a TOML config from the given path into a Config value.
func Load(path string) (*Config, error) {
	v := viper.New()
	v.SetConfigType("toml")
	v.SetConfigFile(path)

	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("failed to read config %q: %w", path, err)
	}

	cfg := DefaultConfig()
	if err := v.Unmarshal(cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}
	if err := cfg.expandPaths(); err != nil {
		return nil, err
	}
	if err := cfg.ApplySecretOverrides(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// ApplySecretOverrides applies secret overrides with strict precedence:
// C4_MYTHIC_HASURA_SECRET_FILE > C4_MYTHIC_HASURA_SECRET > c4.toml.
// A misconfigured, non-regular, oversized, empty, or group/world-readable
// secret file fails closed rather than falling back to c4.toml.
func (c *Config) ApplySecretOverrides() error {
	if rawPath := strings.TrimSpace(os.Getenv(EnvMythicHasuraSecretFile)); rawPath != "" {
		expanded, err := ExpandPath(rawPath)
		if err != nil {
			return fmt.Errorf("%s: %w", EnvMythicHasuraSecretFile, err)
		}
		info, err := os.Stat(expanded)
		if err != nil {
			return fmt.Errorf("%s: inspect %q: %w", EnvMythicHasuraSecretFile, expanded, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s: %q must be a regular file", EnvMythicHasuraSecretFile, expanded)
		}
		if info.Mode().Perm()&0o077 != 0 {
			return fmt.Errorf("%s: %q has insecure permissions %03o (require owner-only, e.g. 0600 or 0400)", EnvMythicHasuraSecretFile, expanded, info.Mode().Perm())
		}
		if info.Size() > maxSecretFileBytes {
			return fmt.Errorf("%s: %q exceeds %d byte limit", EnvMythicHasuraSecretFile, expanded, maxSecretFileBytes)
		}
		raw, err := os.ReadFile(expanded)
		if err != nil {
			return fmt.Errorf("%s: read %q: %w", EnvMythicHasuraSecretFile, expanded, err)
		}
		secret := strings.TrimRight(string(raw), "\r\n")
		if strings.TrimSpace(secret) == "" {
			return fmt.Errorf("%s: %q is empty", EnvMythicHasuraSecretFile, expanded)
		}
		c.Mythic.HasuraSecret = secret
		return nil
	}
	if envVal := strings.TrimSpace(os.Getenv(EnvMythicHasuraSecret)); envVal != "" {
		c.Mythic.HasuraSecret = envVal
	}
	return nil
}

// ExpandPath expands a leading "~" or "~/" to the user's home directory.
// Other values (absolute, relative, URLs) are returned unchanged.
func ExpandPath(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot expand %q: unable to determine home directory: %w", path, err)
		}
		if path == "~" {
			return home, nil
		}
		return filepath.Join(home, path[2:]), nil
	}
	return path, nil
}

// expandPaths expands "~" in every path-valued field so downstream tooling
// (docker compose, os.Stat) never sees a literal tilde.
func (c *Config) expandPaths() error {
	var err error
	expand := func(dst *string) {
		if err != nil || *dst == "" {
			return
		}
		*dst, err = ExpandPath(*dst)
	}
	expand(&c.Defaults.DataDir)
	expand(&c.Mythic.LocalPath)
	expand(&c.Mythic.DataDir)
	expand(&c.Mythic.CAFile)
	expand(&c.Adaptix.LocalPath)
	expand(&c.Sliver.BinaryPath)
	expand(&c.Sliver.RootDir)
	expand(&c.Sliver.LogPath)
	expand(&c.Docker.ComposeDir)
	if err != nil {
		return fmt.Errorf("invalid config path: %w", err)
	}
	return nil
}

// Set updates a single key in the config file at path, keeping every other
// key already in the file. The file is created if it does not exist.
func Set(path, key string, value any) error {
	v := viper.New()
	v.SetConfigType("toml")
	v.SetConfigFile(path)
	if _, err := os.Stat(path); err == nil {
		if err := v.ReadInConfig(); err != nil {
			return fmt.Errorf("failed to read config %q: %w", path, err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("failed to stat config path %q: %w", path, err)
	}
	v.Set(key, value)
	return write(v, path)
}

// write writes v to path as TOML with FileMode. It prefers an atomic temp-file
// + rename so a failed write (e.g. out of disk) leaves the original intact and a
// local user who still has the old file open keeps reading the old inode rather
// than the rotated secret. It follows a symlink to update the link's target,
// refuses to clobber a non-regular file, and falls back to an in-place write
// when the parent directory is not writable or the path is a dangling symlink.
func write(v *viper.Viper, path string) error {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		if fi, serr := os.Stat(resolved); serr == nil && !fi.Mode().IsRegular() {
			return fmt.Errorf("refusing to write config to non-regular file %q", resolved)
		}
		path = resolved
	} else if os.IsNotExist(err) {
		// A dangling symlink resolves to nothing; write in place so the open
		// follows the link and creates its target instead of the rename
		// replacing the link itself.
		if fi, lerr := os.Lstat(path); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
			return writeInPlace(v, path)
		}
	} else {
		return fmt.Errorf("failed to resolve config path %q: %w", path, err)
	}

	dir := filepath.Dir(path)
	if err := EnsureDir(dir); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".c4-*.toml")
	if err != nil {
		// The temp+rename needs a writable parent directory. When the directory
		// is not writable but the existing file is (e.g. a managed config dir),
		// fall back to an in-place write so file ownership still lets the
		// operator save changes. This write cannot be atomic.
		if os.IsPermission(err) {
			return writeInPlace(v, path)
		}
		return fmt.Errorf("failed to create temp config in %q: %w", dir, err)
	}
	tmpPath := tmp.Name()
	// WriteConfigTo uses the configured type (TOML) rather than a filename
	// extension, so a path like config.json still receives TOML that Load reads.
	if err := v.WriteConfigTo(tmp); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to write config %q: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to write config %q: %w", path, err)
	}
	if err := os.Chmod(tmpPath, FileMode); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to set permissions on config %q: %w", path, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to replace config %q: %w", path, err)
	}
	return nil
}

// writeInPlace writes v to path as TOML with FileMode without the temp+rename
// dance, for when the parent directory is not writable or the path is a dangling
// symlink. It tightens an existing file to FileMode before writing so the secret
// never lands in a world-readable file.
func writeInPlace(v *viper.Viper, path string) error {
	if err := os.Chmod(path, FileMode); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to set permissions on config %q: %w", path, err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, FileMode)
	if err != nil {
		return fmt.Errorf("failed to open config %q: %w", path, err)
	}
	if err := v.WriteConfigTo(f); err != nil {
		_ = f.Close()
		return fmt.Errorf("failed to write config %q: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to write config %q: %w", path, err)
	}
	if err := os.Chmod(path, FileMode); err != nil {
		return fmt.Errorf("failed to set permissions on config %q: %w", path, err)
	}
	return nil
}

// EnsureDir creates dir and any missing parents with DirMode. Existing
// directories keep their mode.
func EnsureDir(dir string) error {
	if err := os.MkdirAll(dir, DirMode); err != nil {
		return fmt.Errorf("failed to create config directory %q: %w", dir, err)
	}
	return nil
}

// EnsurePrivateFile tightens an existing config file to FileMode. Load-time
// enforcement matters for files written by older versions or copied into
// place manually: waiting for the next rewrite would leave a Hasura secret
// exposed in the meantime.
func EnsurePrivateFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("inspect config file %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("config file %q is not a regular file", path)
	}
	// Any mode with no group/other access is already confidential. In
	// particular, an owner-read-only 0400 file may live on a read-only mount;
	// requiring exactly 0600 would make even config view fail there.
	if info.Mode().Perm()&0o077 == 0 {
		return nil
	}
	if err := os.Chmod(path, FileMode); err != nil {
		return fmt.Errorf("secure config file %q: %w", path, err)
	}
	return nil
}

// EnsurePrivateDir creates dir when needed and ensures the directory itself
// is private. File permissions alone are insufficient here: a writable
// directory lets another local user replace c4.toml or a provider YAML by
// rename even when the file mode is 0600. A symlinked directory is not
// chmodded automatically because its target may be shared; it must already
// have private permissions.
func EnsurePrivateDir(dir string) error {
	if err := EnsureDir(dir); err != nil {
		return err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("inspect config directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("private directory %q is not a directory", dir)
	}
	if info.Mode().Perm() == DirMode {
		return nil
	}
	if link, err := os.Lstat(dir); err == nil && link.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("private directory %q is a symlink to a directory with mode %03o; tighten it to %03o or replace it with a real directory", dir, info.Mode().Perm(), DirMode)
	}
	if err := os.Chmod(dir, DirMode); err != nil {
		return fmt.Errorf("secure private directory %q: %w", dir, err)
	}
	return nil
}

func splitConfigPath(path string) (dir, name string) {
	dir, name = filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	return dir, name
}

// defaultStateDir returns the .c4 directory entry when dir names that entry
// inside the operator's home, including when the home is reached through an
// alias. The final .c4 component is deliberately not resolved: an unrelated
// symlink to the same target is a custom path, while the default entry itself
// must still reach EnsurePrivateDir's symlink guard. The parent is resolved in
// kernel order so link/../ cannot make one directory look like the other.
func defaultStateDir(dir string) (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", false
	}
	defaultHome, err := provider.ResolveFilesystemPath(home)
	if err != nil {
		return "", false
	}
	entry, err := provider.ResolveFilesystemPathEntry(dir)
	if err != nil || filepath.Base(entry) != ".c4" {
		return "", false
	}
	inputHomeInfo, err := os.Stat(filepath.Dir(entry))
	if err != nil {
		return "", false
	}
	defaultHomeInfo, err := os.Stat(defaultHome)
	if err != nil || !os.SameFile(inputHomeInfo, defaultHomeInfo) {
		return "", false
	}
	return entry, true
}

// Init creates a default config file at the given path if it does not exist.
// Also creates the providers/ directory for exec provider YAML configs.
func Init(path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("config already exists at %q", path)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("failed to stat config path %q: %w", path, err)
	}

	rawDir, name := splitConfigPath(path)
	if name == "" {
		return fmt.Errorf("config path %q must name a file", path)
	}

	// The default state directory is security-sensitive even when it already
	// exists: a group-writable parent lets another local user replace c4.toml
	// or provider YAML by rename. Custom config parents are left to the
	// operator rather than chmodding an arbitrary shared directory. Identify
	// the default before resolving the full path: resolving .c4 itself would
	// erase the distinction between the default symlink and its target.
	if stateDir, isDefault := defaultStateDir(rawDir); isDefault {
		if err := EnsurePrivateDir(stateDir); err != nil {
			return err
		}
	}
	resolvedPath, err := provider.ResolveFilesystemPath(path)
	if err != nil {
		return fmt.Errorf("resolve config path %q: %w", path, err)
	}
	dir := filepath.Dir(resolvedPath)
	providersDir := filepath.Join(dir, "providers")
	if err := EnsurePrivateDir(providersDir); err != nil {
		return err
	}

	file, err := os.OpenFile(resolvedPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, FileMode)
	if err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("config already exists at %q", path)
		}
		return fmt.Errorf("failed to create config %q: %w", path, err)
	}
	if _, err := file.WriteString(defaultConfigText); err != nil {
		_ = file.Close()
		_ = os.Remove(resolvedPath)
		return fmt.Errorf("failed to write config %q: %w", path, err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(resolvedPath)
		return fmt.Errorf("failed to write config %q: %w", path, err)
	}
	return nil
}
