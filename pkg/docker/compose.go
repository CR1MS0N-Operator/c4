// Package docker shells out to the docker compose CLI to manage C2 deployments.
package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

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
		env = append(env, "DOCKER_HOST="+normalizeSocket(m.socket))
	}
	return env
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
	args := append([]string{"inspect", "--format", "{{range .Mounts}}{{.Source}}\n{{end}}"}, ids...)
	out, err = m.runDocker(ctx, args...)
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(out, "\n") {
		src := strings.TrimSpace(line)
		if src == "" {
			continue
		}
		src = filepath.Clean(src)
		if resolved, err := filepath.EvalSymlinks(src); err == nil {
			src = resolved
		}
		if pathsOverlap(abs, src) {
			return true, nil
		}
	}
	return false, nil
}

// resolveMountTarget turns a possibly relative path into the absolute form
// mount comparison needs. Symlinks are resolved through the filesystem first:
// cleaning "link/.." lexically before following the link would erase both
// components and compare against a directory the operator never configured.
// When the path does not exist the absolute form still detects overlap with
// a stale mount source recorded before the deletion; other resolution
// failures fail closed.
func resolveMountTarget(path string) (string, error) {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return filepath.Abs(resolved)
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("resolve %q through the filesystem: %w", path, err)
	}
	return filepath.Abs(path)
}

// pathsOverlap reports whether two absolute, cleaned paths are equal or one
// contains the other.
func pathsOverlap(a, b string) bool {
	sep := string(os.PathSeparator)
	return a == b || strings.HasPrefix(b, a+sep) || strings.HasPrefix(a, b+sep)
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

type composeServiceModel struct {
	Services map[string]struct {
		Volumes []struct {
			Type   string `yaml:"type"`
			Source string `yaml:"source"`
			Target string `yaml:"target"`
		} `yaml:"volumes"`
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
// section the specification's merge is last-key-wins, which is all externality
// resolution needs.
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
		if err := yaml.Unmarshal([]byte(out), &model); err == nil {
			return modelExternalNames(model), nil
		}
	}
	return parseExternalVolumeFiles(ComposeFiles(composeFile))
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
	for _, volume := range svc.Volumes {
		if volume.Target == target {
			if volume.Type != "bind" {
				return "", fmt.Errorf("%s in service %q is a %s volume, not a bind-mounted file c4 can validate", target, service, volume.Type)
			}
			if volume.Source == "" {
				return "", fmt.Errorf("%s in service %q has no host source", target, service)
			}
			return decodeComposeOutputPath(volume.Source), nil
		}
	}
	return "", fmt.Errorf("service %q does not mount %q", service, target)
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

// interpolateEnv substitutes compose-style variable references in a volume
// name: $VAR, ${VAR} and the specification's operator forms ${VAR:-default},
// ${VAR-default}, ${VAR:+alt}, ${VAR+alt} and ${VAR:?error}, ${VAR?error}.
// Sources mirror compose: the process environment overlaid on the project
// .env file, shell environment winning. When the direct-parse fallback runs,
// the deployment-time env file may be gone, but the .env interpolation source
// and the operator's shell are exactly what deploy used, so resolved names
// still match the volumes docker actually holds.
func interpolateEnv(s, envFile string) string {
	fileEnv := map[string]string{}
	if data, err := os.ReadFile(envFile); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			v = strings.TrimSpace(v)
			if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
				v = v[1 : len(v)-1]
			}
			fileEnv[strings.TrimSpace(k)] = v
		}
	}
	lookup := func(key string) (string, bool) {
		if v, ok := os.LookupEnv(key); ok {
			return v, true
		}
		v, ok := fileEnv[key]
		return v, ok
	}
	return interpolateWith(s, lookup)
}

// expandExpr evaluates one ${...} expression body per the compose
// specification's interpolation operators. Operator arguments are themselves
// interpolated: defaults and alternatives nest, exactly as deploy resolved
// them.
func expandExpr(expr string, lookup func(string) (string, bool)) string {
	if idx, op := splitOperator(expr); idx > 0 {
		name, arg := expr[:idx], expr[idx+len(op):]
		v, ok := lookup(name)
		expandArg := func() string { return interpolateWith(arg, lookup) }
		switch op {
		case ":-":
			if !ok || v == "" {
				return expandArg()
			}
			return v
		case "-":
			if !ok {
				return expandArg()
			}
			return v
		case ":+":
			if ok && v != "" {
				return expandArg()
			}
			return ""
		case "+":
			if ok {
				return expandArg()
			}
			return ""
		case ":?", "?":
			// error forms: an unset variable cannot yield a docker
			// volume name, so the expression resolves to empty either
			// way; compose would abort, but teardown cannot.
			return v
		}
	}
	v, _ := lookup(expr)
	return v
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
func interpolateWith(s string, lookup func(string) (string, bool)) string {
	var out strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '$' || i+1 >= len(s) {
			out.WriteByte(s[i])
			i++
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
				out.WriteByte(s[i])
				i++
				continue
			}
			out.WriteString(expandExpr(s[i+2:j-1], lookup))
			i = j
			continue
		}
		j := i + 1
		for j < len(s) && (s[j] == '_' || s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || s[j] >= '0' && s[j] <= '9') {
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
	return out.String()
}

// composeTruthy mirrors the boolean coercion compose applies to scalar
// values: beyond true/false, the YAML 1.1 aliases count.
func composeTruthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "yes", "on", "y":
		return true
	}
	return false
}

// parseExternalVolumeFiles reads the compose files in order// parseExternalVolumeFiles reads the compose files in order and applies the
// specification's merge for the volumes section: entries merge by key, and
// where both declare the same key the later file's attributes win.
func parseExternalVolumeFiles(files []string) (map[string]bool, error) {
	type attrs struct {
		name     string
		external bool
	}
	merged := map[string]attrs{}
	readErr := false
	envFile := ""
	if len(files) > 0 {
		envFile = filepath.Join(filepath.Dir(files[0]), ".env")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			readErr = true
			continue
		}
		var parsed struct {
			Volumes map[string]struct {
				Name     string      `yaml:"name"`
				External interface{} `yaml:"external"`
			} `yaml:"volumes"`
		}
		if err := yaml.Unmarshal(data, &parsed); err != nil {
			readErr = true
			continue
		}
		for key, v := range parsed.Volumes {
			a := merged[key]
			if v.Name != "" {
				a.name = v.Name
			}
			switch ext := v.External.(type) {
			case bool:
				a.external = ext
			case string:
				// An interpolated external flag decodes as a string in raw
				// YAML; compose applies the same coercion after expansion,
				// and its YAML 1.1 aliases (yes, on, y) mean true as well.
				a.external = composeTruthy(interpolateEnv(ext, envFile))
			case map[string]interface{}:
				a.external = true
				if n, ok := ext["name"].(string); ok && n != "" {
					a.name = n
				}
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
		external[interpolateEnv(name, envFile)] = true
	}
	if len(external) == 0 && readErr {
		return nil, fmt.Errorf("compose files unreadable or unparseable; externality unknown")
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
