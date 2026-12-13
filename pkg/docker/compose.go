// Package docker shells out to the docker compose CLI to manage C2 deployments.
package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/CR1MS0N-Operator/c4/pkg/provider"
	"gopkg.in/yaml.v3"
)

// ComposeManager shells out to the docker compose CLI for lifecycle operations.
type ComposeManager struct {
	socket     string
	composeDir string
	profiles   []string
}

// NewComposeManager returns a new ComposeManager.
func NewComposeManager(socket string, composeDir string) *ComposeManager {
	return NewComposeManagerWithProfiles(socket, composeDir, nil)
}

// NewComposeManagerWithProfiles returns a ComposeManager that enables the
// given Compose profiles on every project-scoped command. Profiles are part
// of the project model: a provider that keeps build-only and runtime
// services behind different profiles must use a separate manager for each
// profile so lifecycle commands never accidentally start the other class.
func NewComposeManagerWithProfiles(socket string, composeDir string, profiles []string) *ComposeManager {
	return &ComposeManager{
		socket:     socket,
		composeDir: composeDir,
		profiles:   append([]string(nil), profiles...),
	}
}

// normalizeSocket converts a bare endpoint into a DOCKER_HOST URL. Values
// that already carry a scheme (unix://, tcp://, ssh://, npipe://) are returned
// unchanged. Docker's own parsing treats every schemeless value as TCP — a
// bare hostname picks up its default port — so c4 reserves the unix
// interpretation for values that cannot be hostnames: absolute paths and
// relative paths with a separator. A bare relative socket name is ambiguous
// with a hostname and is treated as TCP like docker does; operators meaning a
// local socket write it as ./docker.sock or unix://docker.sock.
func normalizeSocket(socket string) string {
	if socket == "" || strings.Contains(socket, "://") {
		return socket
	}
	if strings.Contains(socket, "/") {
		return "unix://" + socket
	}
	return "tcp://" + socket
}

func (m *ComposeManager) env() []string {
	env := os.Environ()
	if m.socket != "" {
		env = environmentWith(env, "DOCKER_HOST", normalizeSocket(m.socket))
	}
	return env
}

// environmentWith replaces every existing assignment for key before adding
// the selected value. Some child runtimes resolve duplicates inconsistently;
// a configured socket must deterministically override an ambient daemon.
func environmentWith(env []string, key, value string) []string {
	prefix := key + "="
	filtered := env[:0]
	for _, entry := range env {
		match := strings.HasPrefix(entry, prefix)
		if runtime.GOOS == "windows" && len(entry) >= len(prefix) && strings.EqualFold(entry[:len(prefix)], prefix) {
			match = true
		}
		if !match {
			filtered = append(filtered, entry)
		}
	}
	return append(filtered, key+"="+value)
}

func (m *ComposeManager) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose"}, args...)...)
	cmd.Env = m.env()
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("docker compose %v failed: %w\n%s", args, err, out.String())
	}
	return out.String(), nil
}

// runStdout shells out like run but keeps stderr out of stdout: compose
// warnings (unset optional variables and the like) go to stderr, and output
// meant for machine parsing must not have them interleaved.
func (m *ComposeManager) runStdout(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose"}, args...)...)
	cmd.Env = m.env()
	var out, errout bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errout
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("docker compose %v failed: %w\n%s", args, err, errout.String())
	}
	return out.String(), nil
}

// runDocker shells out to the docker CLI itself (not the compose subcommand).
func (m *ComposeManager) runDocker(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = m.env()
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("docker %v failed: %w\n%s", args, err, out.String())
	}
	return out.String(), nil
}

// runDockerStdout shells out like runDocker but keeps stderr out of stdout
// for output meant for machine parsing.
func (m *ComposeManager) runDockerStdout(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = m.env()
	var out, errout bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errout
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("docker %v failed: %w\n%s", args, err, errout.String())
	}
	return out.String(), nil
}

// composeBaseNames are the compose file names docker compose discovers, in
// priority order (compose.yaml first per the compose specification).
// The ordering matches docker compose's own discovery, verified empirically
// against compose v5: within the modern family .yaml wins, but within the
// legacy family .yml wins.
var composeBaseNames = []string{
	"compose.yaml",
	"compose.yml",
	"docker-compose.yml",
	"docker-compose.yaml",
}

// composeOverrideNames are the override file names, in priority order.
// Override precedence also verified empirically: .yml wins within each
// family, and the modern family wins over legacy regardless of which base
// file is in use.
var composeOverrideNames = []string{
	"compose.override.yml",
	"compose.override.yaml",
	"docker-compose.override.yml",
	"docker-compose.override.yaml",
}

// ComposeFilePath resolves a local path to the base compose file. If
// localPath is a directory, the first existing standard compose file name in
// it wins; when none exists it falls back to compose.yaml so the error
// surfaces from docker compose itself.
func ComposeFilePath(localPath string) string {
	files := ComposeFiles(localPath)
	if len(files) == 0 {
		return localPath
	}
	return files[0]
}

// ComposeFiles resolves a local path to the ordered list of compose files to
// pass with -f: the base file plus its override file when one exists. Passing
// -f explicitly disables docker compose's own override discovery, so the
// override must be listed here or it is silently dropped. If localPath is a
// file it is used as-is with no override discovery.
func ComposeFiles(localPath string) []string {
	info, err := os.Stat(localPath)
	if err != nil || !info.IsDir() {
		return []string{localPath}
	}
	var base string
	for _, name := range composeBaseNames {
		candidate := filepath.Join(localPath, name)
		if _, err := os.Stat(candidate); err == nil {
			base = candidate
			break
		}
	}
	if base == "" {
		base = filepath.Join(localPath, "compose.yaml")
	}
	files := []string{base}
	for _, name := range composeOverrideNames {
		candidate := filepath.Join(localPath, name)
		if _, err := os.Stat(candidate); err == nil {
			files = append(files, candidate)
			break
		}
	}
	return files
}

func fileArgs(localPath string) []string {
	var args []string
	for _, f := range ComposeFiles(localPath) {
		args = append(args, "-f", f)
	}
	return args
}

// projectArgs builds the common docker compose options for one project:
// enabled profiles first, then the explicit project and compose files.
// Keeping these together prevents lifecycle commands from drifting onto a
// different profile or implicit directory-derived project name.
func (m *ComposeManager) projectArgs(name, composeFile string) []string {
	args := make([]string, 0, len(m.profiles)*2+2)
	for _, profile := range m.profiles {
		args = append(args, "--profile", profile)
	}
	args = append(args, "-p", name)
	args = append(args, fileArgs(composeFile)...)
	return args
}

// Build runs docker compose build for the named project and compose file.
func (m *ComposeManager) Build(ctx context.Context, name, composeFile string) error {
	args := append(m.projectArgs(name, composeFile), "build")
	_, err := m.run(ctx, args...)
	return err
}

// Up runs docker compose up -d for the named project and compose file.
func (m *ComposeManager) Up(ctx context.Context, name, composeFile string) error {
	args := append(m.projectArgs(name, composeFile), "up", "-d")
	_, err := m.run(ctx, args...)
	return err
}

// UpOnce runs docker compose in attached mode until a one-shot service
// exits. It is for profiled build/extraction containers, not daemons.
func (m *ComposeManager) UpOnce(ctx context.Context, name, composeFile string) error {
	args := append(m.projectArgs(name, composeFile), "up", "--abort-on-container-exit")
	_, err := m.run(ctx, args...)
	return err
}

// Down runs docker compose down for the named project and compose file.
// When removeVolumes is true, named volumes declared in the compose file are
// removed as well (-v).
func (m *ComposeManager) Down(ctx context.Context, name, composeFile string, removeVolumes bool) error {
	args := append(m.projectArgs(name, composeFile), "down")
	if removeVolumes {
		args = append(args, "-v")
	}
	_, err := m.run(ctx, args...)
	return err
}

// Stop runs docker compose stop for the named project: containers are stopped
// but kept, along with networks, volumes and data.
func (m *ComposeManager) Stop(ctx context.Context, name, composeFile string) error {
	args := append(m.projectArgs(name, composeFile), "stop")
	_, err := m.run(ctx, args...)
	return err
}

func projectContainerArgs(name string, runningOnly bool) []string {
	args := []string{"-p", name, "ps", "-a"}
	if runningOnly {
		args = append(args, "--status", "running")
	}
	return append(args, "-q")
}

// ProjectContainers lists the container IDs belonging to the named compose
// project, running and stopped alike. A project that does not exist yields an
// empty list — docker compose exits zero either way, so callers must treat
// empty as "nothing there" rather than inferring success.
func (m *ComposeManager) ProjectContainers(ctx context.Context, name string) ([]string, error) {
	out, err := m.runStdout(ctx, projectContainerArgs(name, false)...)
	if err != nil {
		return nil, err
	}
	return parseContainerIDs(out), nil
}

// ProjectRunningContainers lists only the running container IDs belonging to
// the named compose project. Comparing it with ProjectContainers distinguishes
// stopped, partially running and fully running projects without inspecting
// every container.
func (m *ComposeManager) ProjectRunningContainers(ctx context.Context, name string) ([]string, error) {
	out, err := m.runStdout(ctx, projectContainerArgs(name, true)...)
	if err != nil {
		return nil, err
	}
	return parseContainerIDs(out), nil
}

func parseContainerIDs(out string) []string {
	var ids []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			ids = append(ids, line)
		}
	}
	return ids
}

// ContainerState is the lifecycle state docker reports for one container in
// a Compose project.
type ContainerState struct {
	ID      string
	Name    string
	Service string
	State   string
	Status  string
}

// ProjectContainerStates returns the state of every container carrying the
// named Compose project label. It deliberately queries docker rather than
// compose ps so status and teardown can still inspect a project whose
// checked-out compose file is unavailable.
func (m *ComposeManager) ProjectContainerStates(ctx context.Context, name string) ([]ContainerState, error) {
	out, err := m.runDocker(ctx, "ps", "-a", "--filter", "label=com.docker.compose.project="+name, "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	return parseContainerStates(out)
}

// parseContainerStates decodes the one-JSON-object-per-line output of
// docker ps --format '{{json .}}'.
func parseContainerStates(out string) ([]ContainerState, error) {
	var states []ContainerState
	for i, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var row struct {
			ID     string `json:"ID"`
			Names  string `json:"Names"`
			Labels string `json:"Labels"`
			State  string `json:"State"`
			Status string `json:"Status"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, fmt.Errorf("parse docker container state line %d: %w", i+1, err)
		}
		states = append(states, ContainerState{
			ID:      row.ID,
			Name:    row.Names,
			Service: dockerLabel(row.Labels, "com.docker.compose.service"),
			State:   row.State,
			Status:  row.Status,
		})
	}
	return states, nil
}

// dockerLabel reads one key from docker ps's comma-separated Labels field.
// Compose service names cannot contain commas, so the split is sufficient
// for the labels lifecycle code consumes.
func dockerLabel(labels, key string) string {
	for _, entry := range strings.Split(labels, ",") {
		k, v, ok := strings.Cut(entry, "=")
		if ok && k == key {
			return v
		}
	}
	return ""
}

// MountsInUse reports whether any container — running or stopped, since a
// stopped container keeps its mount configuration and can be restarted —
// bind-mounts path or a path overlapping it (in either direction). Used
// before deleting host-side data directories. The path is resolved to an
// absolute, symlink-evaluated form first because docker reports mount sources
// as absolute paths; a resolution failure is an error so callers fail closed.
func (m *ComposeManager) MountsInUse(ctx context.Context, path string) (bool, error) {
	abs, err := resolveMountTarget(path)
	if err != nil {
		return false, err
	}
	out, err := m.runDocker(ctx, "ps", "-a", "-q")
	if err != nil {
		return false, err
	}
	var ids []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			ids = append(ids, line)
		}
	}
	if len(ids) == 0 {
		return false, nil
	}
	args := append([]string{"inspect", "--format", "{{json .Mounts}}"}, ids...)
	out, err = m.runDocker(ctx, args...)
	if err != nil {
		return false, err
	}
	sources, err := parseInspectMountSources(out)
	if err != nil {
		return false, err
	}
	for _, src := range sources {
		src, err = resolveMountSource(src)
		if err != nil {
			return false, err
		}
		if pathsOverlap(abs, src) {
			return true, nil
		}
	}
	return false, nil
}

// parseInspectMountSources decodes the one-JSON-array-per-line output of
// docker inspect --format '{{json .Mounts}}'. JSON encoding keeps control
// characters inside a mount source escaped, unlike printing raw sources one
// per line, so a newline in a host path cannot hide an overlapping mount.
func parseInspectMountSources(out string) ([]string, error) {
	var sources []string
	for i, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var mounts []containerMount
		if err := json.Unmarshal([]byte(line), &mounts); err != nil {
			return nil, fmt.Errorf("parse docker inspect mounts line %d: %w", i+1, err)
		}
		for _, mount := range mounts {
			if mount.Source != "" {
				sources = append(sources, mount.Source)
			}
		}
	}
	return sources, nil
}

// resolveMountSource resolves a mount source the way resolveMountTarget
// resolves the purge target. A missing source is still compared after every
// existing symlinked ancestor is resolved because Docker can retain a bind
// mount after its host path is removed; a resolution failure makes overlap
// unknown and must not clear deletion.
func resolveMountSource(source string) (string, error) {
	resolved, err := provider.ResolveFilesystemPath(source)
	if err != nil {
		return "", fmt.Errorf("resolve container mount source %q: %w", source, err)
	}
	return resolved, nil
}

// resolveMountTarget turns a possibly relative path into the absolute form
// mount comparison needs. Symlinks are resolved through the filesystem first:
// cleaning "link/.." lexically before following the link would erase both
// components and compare against a directory the operator never configured.
// When the path does not exist the resolved absolute form still detects
// overlap with a stale mount source recorded before the deletion; resolution
// failures fail closed.
func resolveMountTarget(path string) (string, error) {
	resolved, err := provider.ResolveFilesystemPath(path)
	if err != nil {
		return "", fmt.Errorf("resolve %q through the filesystem: %w", path, err)
	}
	return resolved, nil
}

// pathsOverlap reports whether two absolute, cleaned paths are equal or one
// contains the other. filepath.Rel handles filesystem roots correctly; a
// prefix join would compare "//" for a root parent and miss every child.
func pathsOverlap(a, b string) bool {
	within := func(root, candidate string) bool {
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			root = strings.ToLower(root)
			candidate = strings.ToLower(candidate)
		}
		rel, err := filepath.Rel(root, candidate)
		if err != nil {
			return false
		}
		return rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
	}
	return within(a, b) || within(b, a)
}

// ProjectVolumes lists the names of docker volumes labeled as belonging to
// the named compose project. Volumes survive down without -v, so a project
// can have teardown work left even when no containers remain.
func (m *ComposeManager) ProjectVolumes(ctx context.Context, name string) ([]string, error) {
	out, err := m.runDocker(ctx, "volume", "ls", "-q", "--filter", "label=com.docker.compose.project="+name)
	if err != nil {
		return nil, err
	}
	var vols []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			vols = append(vols, line)
		}
	}
	return vols, nil
}

// Ps returns the process status for the named project.
// composeVolumeModel is the slice of docker compose config output relevant
// to teardown policy: the resolved docker name and externality of each
// declared volume.
type composeVolumeModel struct {
	Volumes map[string]struct {
		Name     string `yaml:"name"`
		External bool   `yaml:"external"`
	} `yaml:"volumes"`
}

type composeServiceVolume struct {
	Type   string `yaml:"type"`
	Source string `yaml:"source"`
	Target string `yaml:"target"`
}

type composeServiceModel struct {
	Services map[string]struct {
		Volumes []composeServiceVolume `yaml:"volumes"`
	} `yaml:"services"`
}

// externalVolumes resolves the effective compose model — overrides included —
// and returns the docker-level names of volumes declared external. Compose
// preserves external volumes across teardown by design, but a volume created
// earlier as a managed one still carries the project label, so the label
// alone must never mark one for deletion.
//
// docker compose config is the primary source because it applies override
// merging and interpolation exactly like deploy did. Teardown must not depend
// on the model validating, though: an env file deleted after deployment or an
// unset variable fails config long after the project deployed fine, so a
// failure falls back to parsing the compose files directly — for the volumes
// section the specification merges entries by key, with later file attributes
// replacing the ones they explicitly set, which is all externality resolution
// needs.
func (m *ComposeManager) externalVolumes(ctx context.Context, name, composeFile string) (map[string]bool, error) {
	args := m.projectArgs(name, composeFile)
	// --no-env-resolution keeps config from loading service env files:
	// those feed the container runtime environment, which teardown does
	// not need, and a file deleted after deployment must not strand the
	// volume model. Regular interpolation still applies, so external
	// volume names resolve exactly as deploy wrote them.
	args = append(args, "config", "--no-env-resolution")
	out, err := m.runStdout(ctx, args...)
	if err == nil {
		var model composeVolumeModel
		if err := yaml.Unmarshal([]byte(out), &model); err != nil {
			return nil, fmt.Errorf("parse rendered compose volume model: %w", err)
		}
		return modelExternalNames(model), nil
	}
	return parseExternalVolumeFiles(ComposeFiles(composeFile), name)
}

// ExternalVolumes resolves the docker-level names of volumes declared
// external in the effective compose model. The result is profile-dependent:
// callers tearing down a multi-profile project must union the results for
// every profile they use.
func (m *ComposeManager) ExternalVolumes(ctx context.Context, name, composeFile string) (map[string]bool, error) {
	return m.externalVolumes(ctx, name, composeFile)
}

// decodeComposeOutputPath reverses Compose's escaping in rendered config.
// Compose writes a model that can be read again, so a literal dollar in an
// interpolated filesystem path is emitted as $$; os.ReadFile needs the
// literal filesystem path instead.
func decodeComposeOutputPath(path string) string {
	return strings.ReplaceAll(path, "$$", "$")
}

// ServiceVolumeSource resolves the host source mounted at target in one
// service of the effective compose model. It intentionally fails closed when
// docker compose cannot render that model: lifecycle security checks must
// validate the same configuration docker will start, not a guessed default.
func (m *ComposeManager) ServiceVolumeSource(ctx context.Context, name, composeFile, service, target string) (string, error) {
	args := append(m.projectArgs(name, composeFile), "config", "--no-env-resolution")
	out, err := m.runStdout(ctx, args...)
	if err != nil {
		return "", err
	}
	var model composeServiceModel
	if err := yaml.Unmarshal([]byte(out), &model); err != nil {
		return "", fmt.Errorf("parse docker compose config: %w", err)
	}
	svc, ok := model.Services[service]
	if !ok {
		return "", fmt.Errorf("service %q not present in effective compose model", service)
	}
	var selected *composeServiceVolume
	for i := range svc.Volumes {
		if svc.Volumes[i].Target == target {
			// Duplicate target declarations normalize to the later mount in
			// docker compose's effective model.
			selected = &svc.Volumes[i]
		}
	}
	if selected == nil {
		return "", fmt.Errorf("service %q does not mount %q", service, target)
	}
	if selected.Type != "bind" {
		return "", fmt.Errorf("%s in service %q is a %s volume, not a bind-mounted file c4 can validate", target, service, selected.Type)
	}
	if selected.Source == "" {
		return "", fmt.Errorf("%s in service %q has no host source", target, service)
	}
	return decodeComposeOutputPath(selected.Source), nil
}

type containerMount struct {
	Type        string `json:"Type"`
	Source      string `json:"Source"`
	Destination string `json:"Destination"`
}

// ContainerMountSource resolves the host source mounted at target on an
// existing container. Unlike compose config, docker inspect describes what
// the container actually uses, including mounts from an older compose model.
func (m *ComposeManager) ContainerMountSource(ctx context.Context, containerID, target string) (string, error) {
	out, err := m.runDockerStdout(ctx, "inspect", "--format", "{{json .Mounts}}", containerID)
	if err != nil {
		return "", err
	}
	var mounts []containerMount
	if err := json.Unmarshal([]byte(out), &mounts); err != nil {
		return "", fmt.Errorf("parse docker inspect mounts: %w", err)
	}
	for _, mount := range mounts {
		if mount.Destination == target {
			if mount.Type != "bind" {
				return "", fmt.Errorf("%s in container %s is a %s mount, not a bind-mounted file c4 can validate", target, containerID, mount.Type)
			}
			if mount.Source == "" {
				return "", fmt.Errorf("%s in container %s has no host source", target, containerID)
			}
			return mount.Source, nil
		}
	}
	return "", fmt.Errorf("container %s does not mount %q", containerID, target)
}

// modelExternalNames reads the normalized docker compose config model.
func modelExternalNames(model composeVolumeModel) map[string]bool {
	external := map[string]bool{}
	for key, v := range model.Volumes {
		if !v.External {
			continue
		}
		name := v.Name
		if name == "" {
			name = key
		}
		external[name] = true
	}
	return external
}

// parseSimpleDotenv parses the subset of compose .env syntax whose meaning is
// exact without implementing compose-go's full parser. The fallback uses it
// only to protect external volumes when the rendered model is unavailable;
// any line whose value could expand, escape, span lines, inherit from the
// process environment, or otherwise mean something different makes the whole
// model unknown instead of authorizing volume deletion from a guessed value.
func parseSimpleDotenv(data string) (map[string]string, error) {
	env := map[string]string{}
	for lineNo, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") || strings.HasPrefix(line, "export\t") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export"))
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d uses unsupported key-only or alternate assignment syntax", lineNo+1)
		}
		key = strings.TrimSpace(key)
		if key == "" || strings.ContainsAny(key, " \t\r\n") {
			return nil, fmt.Errorf("line %d has an invalid variable name", lineNo+1)
		}
		parsed, err := parseSimpleDotenvValue(value)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNo+1, err)
		}
		env[key] = parsed
	}
	return env, nil
}

func parseSimpleDotenvValue(value string) (string, error) {
	value = strings.TrimLeft(value, " \t")
	value = strings.TrimRight(value, " \t\r")
	if value == "" {
		return "", nil
	}
	quote := value[0]
	if quote != '\'' && quote != '"' {
		// Measured compose-go behavior treats " #" as an inline comment
		// introducer, but a tab before '#' remains part of the value.
		for i := 0; i < len(value); i++ {
			if value[i] == '#' && i > 0 && value[i-1] == ' ' {
				value = value[:i]
				break
			}
		}
		value = strings.TrimRight(value, " \t\r")
		if strings.ContainsAny(value, "$\\") {
			return "", fmt.Errorf("unquoted value uses variable expansion or escapes outside the exact fallback subset")
		}
		return value, nil
	}
	if len(value) < 2 || value[len(value)-1] != quote {
		return "", fmt.Errorf("quoted value is unterminated or has trailing content outside the exact fallback subset")
	}
	value = value[1 : len(value)-1]
	if strings.ContainsRune(value, rune(quote)) {
		return "", fmt.Errorf("quoted value contains an unescaped quote outside the exact fallback subset")
	}
	if strings.Contains(value, "\\") {
		return "", fmt.Errorf("quoted value uses escapes outside the exact fallback subset")
	}
	if quote == '"' && strings.Contains(value, "$") {
		return "", fmt.Errorf("double-quoted value uses variable expansion outside the exact fallback subset")
	}
	return value, nil
}

// interpolateEnv substitutes compose-style variable references in a volume
// name: $VAR, ${VAR} and the specification's operator forms ${VAR:-default},
// ${VAR-default}, ${VAR:+alt}, ${VAR+alt} and ${VAR:?error}, ${VAR?error}.
// Sources mirror compose for the exact .env subset above: the process
// environment overlaid on the env files compose would load, shell environment
// winning. Unsupported .env syntax makes interpolation fail closed. When the
// direct-parse fallback runs, a deployment-time env file may be gone, but
// these are the interpolation sources docker uses for a simple project env.
// composeInterpolationEnvFiles selects the env files compose itself would use
// for interpolation. COMPOSE_ENV_FILES is comma-separated, relative entries
// resolve against the invoking working directory, later files override earlier
// ones, and an explicit list takes precedence over COMPOSE_DISABLE_ENV_FILE.
// The default project .env is optional; explicitly listed files are required.
func composeInterpolationEnvFiles(projectDir string) (files []string, required bool, err error) {
	if list, ok := os.LookupEnv("COMPOSE_ENV_FILES"); ok && list != "" {
		for _, file := range strings.Split(list, ",") {
			if file != "" {
				files = append(files, file)
			}
		}
		if len(files) > 0 {
			return files, true, nil
		}
	}
	if raw, ok := os.LookupEnv("COMPOSE_DISABLE_ENV_FILE"); ok {
		disabled, parseErr := strconv.ParseBool(raw)
		if parseErr != nil {
			return nil, false, fmt.Errorf("parse COMPOSE_DISABLE_ENV_FILE: %w", parseErr)
		}
		if disabled {
			return nil, false, nil
		}
	}
	return []string{filepath.Join(projectDir, ".env")}, false, nil
}

func interpolateEnv(s string, envFiles []string, envFilesRequired bool, projectName string) (string, error) {
	fileEnv := map[string]string{}
	for _, envFile := range envFiles {
		data, err := os.ReadFile(envFile)
		switch {
		case err == nil:
			parsed, err := parseSimpleDotenv(string(data))
			if err != nil {
				return "", fmt.Errorf("parse compose env file %q: %w", envFile, err)
			}
			for key, value := range parsed {
				fileEnv[key] = value
			}
		case !os.IsNotExist(err):
			return "", fmt.Errorf("read compose env file %q: %w", envFile, err)
		case envFilesRequired:
			return "", fmt.Errorf("read compose env file %q: %w", envFile, err)
		}
	}
	lookup := func(key string) (string, bool) {
		// docker compose's explicit -p project wins over both the process
		// environment and .env when the project name itself is interpolated.
		if key == "COMPOSE_PROJECT_NAME" && projectName != "" {
			return projectName, true
		}
		if v, ok := os.LookupEnv(key); ok {
			return v, true
		}
		v, ok := fileEnv[key]
		return v, ok
	}
	return interpolateWith(s, lookup)
}

func validComposeVariableName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if c != '_' && !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// expandExpr evaluates one ${...} expression body per the compose
// specification's interpolation operators. Operator arguments are themselves
// interpolated: defaults and alternatives nest, exactly as deploy resolved
// them. Escaped dollars inside braces are the exception: their exact lexer
// interaction is subtle, so they make externality unknown rather than guessed.
func expandExpr(expr string, lookup func(string) (string, bool)) (string, error) {
	if strings.Contains(expr, "$$") {
		return "", fmt.Errorf("escaped dollars inside braced compose interpolation are outside the exact fallback subset")
	}
	if idx, op := splitOperator(expr); idx > 0 {
		name, arg := expr[:idx], expr[idx+len(op):]
		if !validComposeVariableName(name) {
			return "", fmt.Errorf("invalid compose variable name %q", name)
		}
		v, ok := lookup(name)
		switch op {
		case ":-":
			if !ok || v == "" {
				return interpolateWith(arg, lookup)
			}
			return v, nil
		case "-":
			if !ok {
				return interpolateWith(arg, lookup)
			}
			return v, nil
		case ":+":
			if ok && v != "" {
				return interpolateWith(arg, lookup)
			}
			return "", nil
		case "+":
			if ok {
				return interpolateWith(arg, lookup)
			}
			return "", nil
		case ":?":
			if !ok || v == "" {
				return "", fmt.Errorf("required compose variable %s is unset or empty", name)
			}
			return v, nil
		case "?":
			if !ok {
				return "", fmt.Errorf("required compose variable %s is unset", name)
			}
			return v, nil
		}
	}
	if !validComposeVariableName(expr) {
		return "", fmt.Errorf("invalid compose variable expression %q", expr)
	}
	v, _ := lookup(expr)
	return v, nil
}

// splitOperator locates the first interpolation operator outside nested
// braces; variable names are alphanumeric plus underscore, so the first
// operator character at depth zero is the expression's operator.
func splitOperator(expr string) (int, string) {
	depth := 0
	for i := 0; i < len(expr); i++ {
		switch expr[i] {
		case '{':
			depth++
		case '}':
			depth--
		case '-', '+', '?', ':':
			if depth == 0 {
				for _, op := range []string{":-", ":+", ":?", "-", "+", "?"} {
					if strings.HasPrefix(expr[i:], op) {
						return i, op
					}
				}
			}
		}
	}
	return -1, ""
}

// interpolateWith expands $VAR and ${...} references in s using lookup,
// recursing through nested operator arguments.
func interpolateWith(s string, lookup func(string) (string, bool)) (string, error) {
	var out strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '$' || i+1 >= len(s) {
			out.WriteByte(s[i])
			i++
			continue
		}
		if s[i+1] == '$' {
			out.WriteByte('$')
			i += 2
			continue
		}
		if s[i+1] == '{' {
			depth := 1
			j := i + 2
			for j < len(s) && depth > 0 {
				if s[j] == '{' {
					depth++
				} else if s[j] == '}' {
					depth--
				}
				j++
			}
			if depth != 0 {
				return "", fmt.Errorf("unterminated compose interpolation in %q", s)
			}
			expanded, err := expandExpr(s[i+2:j-1], lookup)
			if err != nil {
				return "", err
			}
			out.WriteString(expanded)
			i = j
			continue
		}
		j := i + 1
		for j < len(s) {
			c := s[j]
			letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
			if c != '_' && !letter && (j == i+1 || c < '0' || c > '9') {
				break
			}
			j++
		}
		if j == i+1 {
			out.WriteByte(s[i])
			i++
			continue
		}
		v, _ := lookup(s[i+1 : j])
		out.WriteString(v)
		i = j
	}
	return out.String(), nil
}

// composeTruthy mirrors the boolean coercion compose applies to scalar
// external values after interpolation. YAML 1.1 aliases count, surrounding
// whitespace does not make a string boolean, and unknown values fail rather
// than being coerced false.
func composeTruthy(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "true", "yes", "on", "y":
		return true, nil
	case "false", "no", "off", "n":
		return false, nil
	}
	return false, fmt.Errorf("invalid compose boolean %q", s)
}

// parseExternalVolumeFiles reads the compose files in order and applies the
// specification's merge for the volumes section: entries merge by key, and
// where both declare the same key the later file's attributes win.
func parseExternalVolumeFiles(files []string, projectName string) (map[string]bool, error) {
	type attrs struct {
		name        string
		nameSet     bool
		external    bool
		externalSet bool
	}
	merged := map[string]attrs{}
	var resolveErrs []error
	projectDir := ""
	if len(files) > 0 {
		projectDir = filepath.Dir(files[0])
	}
	envFiles, envFilesRequired, envFilesErr := composeInterpolationEnvFiles(projectDir)
	if envFilesErr != nil {
		resolveErrs = append(resolveErrs, envFilesErr)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			resolveErrs = append(resolveErrs, fmt.Errorf("read %s: %w", f, err))
			continue
		}
		var parsed struct {
			Include interface{} `yaml:"include"`
			Volumes map[string]struct {
				Name     *string     `yaml:"name"`
				External interface{} `yaml:"external"`
			} `yaml:"volumes"`
		}
		if err := yaml.Unmarshal(data, &parsed); err != nil {
			resolveErrs = append(resolveErrs, fmt.Errorf("parse %s: %w", f, err))
			continue
		}
		var rawParsed struct {
			Volumes map[string]map[string]interface{} `yaml:"volumes"`
		}
		if err := yaml.Unmarshal(data, &rawParsed); err != nil {
			resolveErrs = append(resolveErrs, fmt.Errorf("parse raw volume fields in %s: %w", f, err))
			continue
		}
		if parsed.Include != nil {
			resolveErrs = append(resolveErrs, fmt.Errorf("parse %s: include directives are not resolved by the fallback", f))
			continue
		}
		for key, v := range parsed.Volumes {
			if strings.Contains(key, "$") {
				resolveErrs = append(resolveErrs, fmt.Errorf("volume key %q uses interpolation outside the exact fallback subset", key))
				continue
			}
			a := merged[key]
			rawFields := rawParsed.Volumes[key]
			for field := range rawFields {
				switch field {
				case "name", "external", "driver", "driver_opts", "labels":
				default:
					if !strings.HasPrefix(field, "x-") {
						resolveErrs = append(resolveErrs, fmt.Errorf("volume %q has unsupported attribute %q", key, field))
					}
				}
			}
			if rawName, present := rawFields["name"]; present {
				if rawName == nil {
					if !a.nameSet {
						resolveErrs = append(resolveErrs, fmt.Errorf("name for volume %q has unsupported type <nil>", key))
					}
				} else {
					n, ok := rawName.(string)
					if !ok {
						resolveErrs = append(resolveErrs, fmt.Errorf("name for volume %q has unsupported type %T", key, rawName))
					} else {
						a.name = n
						a.nameSet = true
					}
				}
			}
			rawExternal, externalPresent := rawFields["external"]
			if externalPresent && rawExternal == nil {
				if !a.externalSet {
					resolveErrs = append(resolveErrs, fmt.Errorf("external flag for volume %q has unsupported type <nil>", key))
				}
			} else if externalPresent {
				a.externalSet = true
			}
			switch ext := v.External.(type) {
			case bool:
				a.external = ext
			case string:
				// An interpolated external flag decodes as a string in raw
				// YAML; compose applies the same coercion after expansion,
				// and its YAML 1.1 aliases (yes, on, y) mean true as well.
				expanded, err := interpolateEnv(ext, envFiles, envFilesRequired, projectName)
				if err != nil {
					resolveErrs = append(resolveErrs, fmt.Errorf("external flag for volume %q: %w", key, err))
				} else if truthy, err := composeTruthy(expanded); err != nil {
					resolveErrs = append(resolveErrs, fmt.Errorf("external flag for volume %q: %w", key, err))
				} else {
					a.external = truthy
				}
			case map[string]interface{}:
				a.external = true
				for field := range ext {
					if field != "name" {
						resolveErrs = append(resolveErrs, fmt.Errorf("external flag for volume %q has unsupported object field %q", key, field))
					}
				}
				if rawName, present := ext["name"]; present {
					n, ok := rawName.(string)
					if !ok {
						resolveErrs = append(resolveErrs, fmt.Errorf("external name for volume %q has unsupported type %T", key, rawName))
						merged[key] = a
						continue
					}
					if a.name != "" && n != a.name {
						resolveErrs = append(resolveErrs, fmt.Errorf("external name for volume %q conflicts with top-level volume name", key))
					} else if n != "" {
						a.name = n
					}
				}
			case nil:
				// Attribute absent, or explicit null after validation above.
			default:
				resolveErrs = append(resolveErrs, fmt.Errorf("external flag for volume %q has unsupported type %T", key, ext))
			}
			merged[key] = a
		}
	}
	external := map[string]bool{}
	for key, a := range merged {
		if !a.external {
			continue
		}
		name := a.name
		if name == "" {
			name = key
		}
		expanded, err := interpolateEnv(name, envFiles, envFilesRequired, projectName)
		if err != nil {
			resolveErrs = append(resolveErrs, fmt.Errorf("name for volume %q: %w", key, err))
			continue
		}
		external[expanded] = true
	}
	if len(resolveErrs) > 0 {
		return nil, fmt.Errorf("compose externality unknown: %w", errors.Join(resolveErrs...))
	}
	return external, nil
}

// RemoveRetiredVolumes deletes project-labeled volumes still present after
// down -v: volumes the current compose file no longer declares are not
// compose's job, but they carry the project label and belong to the project.
// Volumes the effective compose model declares external are excluded from
// both removal and the remaining-set it returns, because the operator
// declared them to survive teardown. A failure to resolve the model skips
// removal entirely — externality is then unknown and deletion would be a
// guess.
func (m *ComposeManager) RemoveRetiredVolumes(ctx context.Context, name, composeFile string) ([]string, error) {
	present, err := m.ProjectVolumes(ctx, name)
	if err != nil {
		return nil, err
	}
	if len(present) == 0 {
		return nil, nil
	}

	external, err := m.externalVolumes(ctx, name, composeFile)
	if err != nil {
		return nil, err
	}
	filter := func(volumes []string) []string {
		var out []string
		for _, v := range volumes {
			if !external[v] {
				out = append(out, v)
			}
		}
		return out
	}

	remove := filter(present)
	if len(remove) == 0 {
		return nil, nil
	}
	rmErr := m.RemoveVolumes(ctx, remove)
	after, err := m.ProjectVolumes(ctx, name)
	if err != nil {
		return nil, err
	}
	return filter(after), rmErr
}

// RemoveVolumes deletes the named docker volumes. Volumes are only ever
// passed here after their compose project label confirmed ownership, and
// docker itself refuses removal of a volume a container still uses.
func (m *ComposeManager) RemoveVolumes(ctx context.Context, volumes []string) error {
	if len(volumes) == 0 {
		return nil
	}
	args := append([]string{"volume", "rm"}, volumes...)
	out, err := m.runDocker(ctx, args...)
	if err != nil {
		return fmt.Errorf("docker volume rm %s: %w (%s)", strings.Join(volumes, ", "), err, strings.TrimSpace(out))
	}
	return nil
}
