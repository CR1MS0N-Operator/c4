package docker

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNormalizeSocket(t *testing.T) {
	cases := map[string]string{
		"":                            "",
		"/var/run/docker.sock":        "unix:///var/run/docker.sock",
		"unix:///var/run/docker.sock": "unix:///var/run/docker.sock",
		"tcp://localhost:2375":        "tcp://localhost:2375",
		"ssh://user@host":             "ssh://user@host",
		// Schemeless values are TCP endpoints in docker's own parsing, bare
		// hostnames included: docker supplies its default port for them.
		"localhost:2375":    "tcp://localhost:2375",
		"192.168.1.10:2376": "tcp://192.168.1.10:2376",
		"[::1]:2375":        "tcp://[::1]:2375",
		"localhost":         "tcp://localhost",
		"docker.sock":       "tcp://docker.sock",
		// Values that cannot be hostnames stay unix sockets: absolute paths
		// and relative paths written with a separator.
		"./relative.sock": "unix://./relative.sock",
		"run/docker.sock": "unix://run/docker.sock",
		"host:notaport":   "tcp://host:notaport",
	}
	for in, want := range cases {
		if got := normalizeSocket(in); got != want {
			t.Errorf("normalizeSocket(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestComposeManagerEnvOverridesDockerHost(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://ambient.example:2375")
	m := NewComposeManager("/run/custom.sock", "")
	count := 0
	for _, entry := range m.env() {
		if strings.HasPrefix(entry, "DOCKER_HOST=") {
			count++
			if entry != "DOCKER_HOST=unix:///run/custom.sock" {
				t.Fatalf("DOCKER_HOST = %q, want configured socket override", entry)
			}
		}
	}
	if count != 1 {
		t.Fatalf("DOCKER_HOST entries = %d, want exactly one", count)
	}
}

func TestComposeFilesDirDiscovery(t *testing.T) {
	dir := t.TempDir()

	// compose.yaml wins over docker-compose.yml per the compose spec.
	for _, name := range []string{"compose.yaml", "docker-compose.yml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("services: {}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := ComposeFiles(dir)
	if len(files) == 0 || files[0] != filepath.Join(dir, "compose.yaml") {
		t.Fatalf("ComposeFiles base = %v, want compose.yaml first", files)
	}

	// docker-compose.yaml-only install must be discovered too.
	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, "docker-compose.yaml"), []byte("services: {}"), 0o600); err != nil {
		t.Fatal(err)
	}
	files = ComposeFiles(dir2)
	if len(files) != 1 || files[0] != filepath.Join(dir2, "docker-compose.yaml") {
		t.Fatalf("ComposeFiles = %v, want docker-compose.yaml", files)
	}
}

func TestComposeFilesOverrideIncluded(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"compose.yaml", "compose.override.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("services: {}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := ComposeFiles(dir)
	if len(files) != 2 {
		t.Fatalf("ComposeFiles = %v, want base + override", files)
	}
	if files[1] != filepath.Join(dir, "compose.override.yaml") {
		t.Fatalf("override = %q, want compose.override.yaml", files[1])
	}
}

func TestComposeFilesExplicitFile(t *testing.T) {
	// A file path is used as-is; no override discovery applies.
	got := ComposeFiles("/some/path/custom.yml")
	if len(got) != 1 || got[0] != "/some/path/custom.yml" {
		t.Fatalf("ComposeFiles(file) = %v", got)
	}
}

func TestComposeFilesMissingDir(t *testing.T) {
	// A directory without compose files falls back to compose.yaml so the
	// error surfaces from docker compose itself.
	dir := t.TempDir()
	got := ComposeFiles(dir)
	if len(got) != 1 || got[0] != filepath.Join(dir, "compose.yaml") {
		t.Fatalf("ComposeFiles(empty dir) = %v", got)
	}
}

// TestComposeFilesPrecedenceMatchesDocker pins the discovery order measured
// against docker compose itself: within the legacy family .yml beats .yaml,
// and override files prefer .yml within each family, modern before legacy.
func TestComposeFilesPrecedenceMatchesDocker(t *testing.T) {
	cases := []struct {
		files        []string
		wantBase     string
		wantOverride string
	}{
		{[]string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"}, "compose.yaml", ""},
		{[]string{"compose.yml", "docker-compose.yaml"}, "compose.yml", ""},
		{[]string{"docker-compose.yaml", "docker-compose.yml"}, "docker-compose.yml", ""},
		{[]string{"compose.yaml", "compose.override.yaml", "compose.override.yml"}, "compose.yaml", "compose.override.yml"},
		{[]string{"compose.yaml", "compose.override.yaml", "docker-compose.override.yml"}, "compose.yaml", "compose.override.yaml"},
		{[]string{"docker-compose.yml", "docker-compose.override.yaml", "docker-compose.override.yml"}, "docker-compose.yml", "docker-compose.override.yml"},
	}
	for _, c := range cases {
		dir := t.TempDir()
		for _, f := range c.files {
			if err := os.WriteFile(filepath.Join(dir, f), []byte("services: {}"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		got := ComposeFiles(dir)
		if got[0] != filepath.Join(dir, c.wantBase) {
			t.Errorf("%v: base = %s, want %s", c.files, filepath.Base(got[0]), c.wantBase)
		}
		var override string
		if len(got) > 1 {
			override = filepath.Base(got[1])
		}
		if override != c.wantOverride {
			t.Errorf("%v: override = %q, want %q", c.files, override, c.wantOverride)
		}
	}
}

// TestRelativeMountTargetOverlap covers a relative data_dir compared with
// docker's absolute mount sources: equal, parent and child mounts must all be
// detected once the target is resolved from the working directory.
func TestRelativeMountTargetOverlap(t *testing.T) {
	wd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wd, "shared", "db"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(wd)

	target, err := resolveMountTarget("shared")
	if err != nil {
		t.Fatal(err)
	}
	realWd, err := filepath.EvalSymlinks(wd)
	if err != nil {
		t.Fatal(err)
	}
	if target != filepath.Join(realWd, "shared") {
		t.Fatalf("resolveMountTarget = %q, want absolute %q", target, filepath.Join(realWd, "shared"))
	}
	for _, src := range []string{
		filepath.Join(realWd, "shared"),       // equal
		filepath.Join(realWd, "shared", "db"), // child mount
		realWd,                                // parent mount
	} {
		if !pathsOverlap(target, src) {
			t.Errorf("pathsOverlap(%q, %q) = false, want true", target, src)
		}
	}
	if pathsOverlap(target, filepath.Join(realWd, "shared-other")) {
		t.Error("sibling with shared prefix wrongly treated as overlapping")
	}
}

func TestResolveMountSourceFailsClosedForNonDirectoryTraversal(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveMountSource(filepath.Join(file, "child")); err == nil {
		t.Fatal("mount source traversal through a file must fail closed")
	}
}

func TestParseInspectMountSourcesKeepsNewlineInPath(t *testing.T) {
	out := `[{"Type":"bind","Source":"/tmp/with\nnewline","Destination":"/x"}]` + "\n" +
		`[{"Type":"bind","Source":"/other","Destination":"/y"}]` + "\n"
	sources, err := parseInspectMountSources(out)
	if err != nil {
		t.Fatalf("parseInspectMountSources: %v", err)
	}
	if len(sources) != 2 || sources[0] != "/tmp/with\nnewline" || sources[1] != "/other" {
		t.Fatalf("sources = %#v", sources)
	}
}

func TestPathsOverlapFilesystemRoot(t *testing.T) {
	root := filepath.VolumeName(os.TempDir()) + string(filepath.Separator)
	child := filepath.Join(os.TempDir(), "c4-mount-check")
	if !pathsOverlap(root, child) {
		t.Fatalf("pathsOverlap(%q, %q) = false, want true", root, child)
	}
}

func TestParseExternalVolumeFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := dir + "/" + name
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	base := write("compose.yaml", `services:
  db:
    image: x
volumes:
  managed:
  converted:
    external: true
    name: proj_converted
  implicit:
    external: true
`)
	override := write("compose.override.yaml", `volumes:
  flipped:
    external: true
  converted:
    external: false
`)
	got, err := parseExternalVolumeFiles([]string{base, override}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !got["proj_converted"] == false {
		// override flips converted back to managed: must not be external
	}
	if got["proj_converted"] {
		t.Error("override returning converted to managed was not honored")
	}
	if !got["implicit"] {
		t.Error("external volume without explicit name must use the key as docker name")
	}
	if !got["flipped"] {
		t.Error("override-declared external volume missing")
	}
	if got["managed"] {
		t.Error("managed volume must not be external")
	}
}

func TestParseExternalVolumeFilesEmptyOverrideNameClearsBaseName(t *testing.T) {
	dir := t.TempDir()
	base := dir + "/compose.yaml"
	override := dir + "/compose.override.yaml"
	if err := os.WriteFile(base, []byte(`volumes:
  data:
    external: true
    name: customvol
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(override, []byte(`volumes:
  data:
    name: ""
`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := parseExternalVolumeFiles([]string{base, override}, "")
	if err != nil {
		t.Fatal(err)
	}
	if got["customvol"] || !got["data"] {
		t.Fatalf("empty override name did not restore key-based external name: %v", got)
	}
}

func TestParseExternalVolumeFilesObjectForm(t *testing.T) {
	dir := t.TempDir()
	p := dir + "/compose.yaml"
	os.WriteFile(p, []byte(`volumes:
  legacy:
    external:
      name: realvol
`), 0o644)
	got, err := parseExternalVolumeFiles([]string{p}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !got["realvol"] {
		t.Errorf("object-form external name not resolved: %v", got)
	}
}

func TestParseExternalVolumeFilesExplicitNullAttributes(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, tc := range []struct {
		name    string
		content string
	}{
		{"external-null", "volumes:\n  data:\n    external: null\n"},
		{"name-null", "volumes:\n  data:\n    external: true\n    name: null\n"},
	} {
		if _, err := parseExternalVolumeFiles([]string{write(tc.name+".yaml", tc.content)}, ""); err == nil {
			t.Errorf("%s in a base file must fail closed instead of becoming absent", tc.name)
		}
	}

	base := write("compose.yaml", `volumes:
  data:
    external: true
    name: customvol
`)
	override := write("compose.override.yaml", `volumes:
  data:
    external: null
    name: null
`)
	got, err := parseExternalVolumeFiles([]string{base, override}, "")
	if err != nil {
		t.Fatalf("null override attributes must preserve the base attributes: %v", err)
	}
	if !got["customvol"] {
		t.Fatalf("null override attributes did not preserve external base volume: %v", got)
	}
}

func TestParseExternalVolumeFilesUnknownAttributeFailsClosed(t *testing.T) {
	dir := t.TempDir()
	compose := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(compose, []byte(`volumes:
  data:
    external: true
    unexpected: true
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseExternalVolumeFiles([]string{compose}, ""); err == nil {
		t.Fatal("unknown volume attributes must not be ignored in the security fallback")
	}
}

func TestParseExternalVolumeFilesAcceptsSpecAttributesAndExtensions(t *testing.T) {
	dir := t.TempDir()
	compose := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(compose, []byte(`volumes:
  data:
    external: true
    driver: local
    driver_opts:
      type: none
    labels:
      com.example: test
    x-operator: true
`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := parseExternalVolumeFiles([]string{compose}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !got["data"] {
		t.Fatalf("specification volume attributes rejected: %v", got)
	}
}

// Regression for warnings in config output: externality resolution must not
// depend on docker compose config validating the deployment (missing env
// files, unset variables), because teardown happens long after deploy.
func TestParseExternalVolumeFilesUnreadable(t *testing.T) {
	if _, err := parseExternalVolumeFiles([]string{"/nonexistent/compose.yaml"}, ""); err == nil {
		t.Error("unreadable compose files must surface an error so removal is skipped")
	}
}

func TestParseExternalVolumeFilesPartialReadFailsClosed(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(base, []byte(`volumes:
  pgdata:
    external: true
`), 0o644); err != nil {
		t.Fatal(err)
	}
	missingOverride := filepath.Join(dir, "compose.override.yaml")
	if _, err := parseExternalVolumeFiles([]string{base, missingOverride}, ""); err == nil {
		t.Fatal("partial compose externality data must surface an error instead of authorizing deletion")
	}

	invalidOverride := filepath.Join(dir, "compose.override.yaml")
	if err := os.WriteFile(invalidOverride, []byte("volumes: [not-a-map]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseExternalVolumeFiles([]string{base, invalidOverride}, ""); err == nil {
		t.Fatal("partially parseable compose externality data must surface an error instead of authorizing deletion")
	}
}

// Regression for interpolated external names: when the fallback parser runs
// (deployment env file gone), ${VAR} in a volume name must still resolve
// through the project .env file, or the external volume is deleted.
func TestParseExternalVolumeFilesInterpolatesNames(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(dir+"/compose.yaml", []byte(`volumes:
  pgdata:
    external: true
    name: ${PROJECT}_pgdata
`), 0o644)
	os.WriteFile(dir+"/.env", []byte("PROJECT=myproj\n"), 0o644)
	got, err := parseExternalVolumeFiles([]string{dir + "/compose.yaml"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !got["myproj_pgdata"] {
		t.Errorf("interpolated external name not resolved: %v", got)
	}
}

// Regression for compose-spec interpolation operators: ${VAR:-default} must
// resolve when unset, and string-valued external flags must coerce after
// expansion — both arise only in the raw-YAML fallback path.
func TestInterpolateEnvOperators(t *testing.T) {
	dir := t.TempDir()
	env := dir + "/.env"
	os.WriteFile(env, []byte("SET=fromenv\n"), 0o644)
	cases := map[string]string{
		"${UNSET:-def}":   "def",
		"${UNSET-def}":    "def",
		"${SET:-def}":     "fromenv",
		"${SET:+alt}":     "alt",
		"${UNSET+alt}":    "",
		"pre_${SET}_post": "pre_fromenv_post",
		"$SET":            "fromenv",
		"escaped_$${SET}": "escaped_${SET}",
		"positional_$1":   "positional_$1",
		"plain":           "plain",
		"${PARTIAL:-a_b}": "a_b",
	}
	for in, want := range cases {
		got, err := interpolateEnv(in, []string{env}, false, "")
		if err != nil {
			t.Errorf("interpolateEnv(%q): %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("interpolateEnv(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseSimpleDotenvExactSubset(t *testing.T) {
	got, err := parseSimpleDotenv(`# comment
export PROJECT=myproj
PLAIN=value # comment
TABBED=value	# comment
HASH=abc#def
SQUOTED='literal$value'
DQUOTED="simple"
EMPTY=
`)
	if err != nil {
		t.Fatalf("parseSimpleDotenv: %v", err)
	}
	want := map[string]string{
		"PROJECT": "myproj",
		"PLAIN":   "value",
		"TABBED":  "value\t# comment",
		"HASH":    "abc#def",
		"SQUOTED": "literal$value",
		"DQUOTED": "simple",
		"EMPTY":   "",
	}
	for key, wantValue := range want {
		if got[key] != wantValue {
			t.Errorf("%s = %q, want %q", key, got[key], wantValue)
		}
	}
}

func TestParseSimpleDotenvUnsupportedSyntaxFailsClosed(t *testing.T) {
	for _, data := range []string{
		"PROJECT\n",
		"PROJECT: value\n",
		"PROJECT=\"$HOME/x\"\n",
		"PROJECT=$$x\n",
		"PROJECT=value\\\n",
		"PROJECT='it\\'s'\n",
		"PROJECT='it''s'\n",
		"PROJECT=\"unterminated\n",
	} {
		if _, err := parseSimpleDotenv(data); err == nil {
			t.Errorf("parseSimpleDotenv(%q) succeeded outside the exact fallback subset", data)
		}
	}
}

func TestInterpolateEnvRequiredVariableFailsClosed(t *testing.T) {
	dir := t.TempDir()
	env := dir + "/.env"
	if err := os.WriteFile(env, []byte("EMPTY=\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"${UNSET:?err}", "${UNSET?err}", "${EMPTY:?err}"} {
		if _, err := interpolateEnv(in, []string{env}, false, ""); err == nil {
			t.Errorf("interpolateEnv(%q) succeeded, want unresolved-required-variable error", in)
		}
	}
	for _, in := range []string{"${UNSET", "${UNSET:foo}", "${}", "${1BAD}", "${UNSET:-$${x}}"} {
		if _, err := interpolateEnv(in, []string{env}, false, ""); err == nil {
			t.Errorf("interpolateEnv(%q) succeeded, want malformed-expression error", in)
		}
	}
	if _, err := interpolateEnv("${SET:-fallback}", []string{dir}, false, ""); err == nil {
		t.Error("unreadable compose env file must fail closed instead of being treated as absent")
	}
}

func TestParseExternalVolumeFilesInterpolatesExplicitProjectName(t *testing.T) {
	dir := t.TempDir()
	compose := dir + "/compose.yaml"
	if err := os.WriteFile(compose, []byte(`volumes:
  pgdata:
    external: true
    name: ${COMPOSE_PROJECT_NAME}_data
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/.env", []byte("COMPOSE_PROJECT_NAME=fileproj\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPOSE_PROJECT_NAME", "envproj")
	got, err := parseExternalVolumeFiles([]string{compose}, "flagproj")
	if err != nil {
		t.Fatal(err)
	}
	if !got["flagproj_data"] || len(got) != 1 {
		t.Fatalf("external volumes = %#v, want only explicit project-derived name", got)
	}
}

func TestComposeInterpolationEnvFilesHonorsComposeEnvFiles(t *testing.T) {
	dir := t.TempDir()
	one := filepath.Join(dir, "one.env")
	two := filepath.Join(dir, "two.env")
	if err := os.WriteFile(one, []byte("X=one\nY=one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(two, []byte("Y=two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPOSE_ENV_FILES", one+","+two)
	files, required, err := composeInterpolationEnvFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !required || len(files) != 2 {
		t.Fatalf("env files = %v required %v", files, required)
	}
	got, err := interpolateEnv("${X}_${Y}", files, required, "")
	if err != nil {
		t.Fatal(err)
	}
	if got != "one_two" {
		t.Fatalf("interpolated value = %q, want later env file override", got)
	}
}

func TestComposeInterpolationEnvFilesExplicitMissingFailsClosed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMPOSE_ENV_FILES", filepath.Join(dir, "missing.env"))
	files, required, err := composeInterpolationEnvFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := interpolateEnv("${X:-fallback}", files, required, ""); err == nil {
		t.Fatal("missing explicitly configured env file must fail closed")
	}
}

func TestComposeInterpolationEnvFilesEmptyEntriesUseDefaultEnv(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("X=file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPOSE_ENV_FILES", ",,,")
	files, required, err := composeInterpolationEnvFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := interpolateEnv("${X:-fallback}", files, required, "")
	if err != nil {
		t.Fatal(err)
	}
	if got != "file" {
		t.Fatalf("interpolated value = %q, want default .env", got)
	}
}

func TestComposeInterpolationEnvFilesDisableEnvFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("X=file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPOSE_DISABLE_ENV_FILE", "true")
	files, required, err := composeInterpolationEnvFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := interpolateEnv("${X:-fallback}", files, required, "")
	if err != nil {
		t.Fatal(err)
	}
	if got != "fallback" {
		t.Fatalf("interpolated value = %q, want disabled .env", got)
	}
}

func TestComposeInterpolationEnvFilesInvalidDisableFailsClosed(t *testing.T) {
	t.Setenv("COMPOSE_DISABLE_ENV_FILE", "not-a-bool")
	if _, _, err := composeInterpolationEnvFiles(t.TempDir()); err == nil {
		t.Fatal("invalid COMPOSE_DISABLE_ENV_FILE must fail closed")
	}
}

func TestParseExternalVolumeFilesRequiredVariableFailsClosed(t *testing.T) {
	dir := t.TempDir()
	compose := dir + "/compose.yaml"
	if err := os.WriteFile(compose, []byte(`volumes:
  pgdata:
    external: true
    name: ${PROJECT:?required}_pgdata
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseExternalVolumeFiles([]string{compose}, ""); err == nil {
		t.Fatal("unresolved required interpolation must not authorize volume deletion")
	}
}

func TestParseExternalVolumeFilesInterpolatedKeyFailsClosed(t *testing.T) {
	dir := t.TempDir()
	compose := dir + "/compose.yaml"
	if err := os.WriteFile(compose, []byte(`volumes:
  ${VOLKEY}:
    external: true
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseExternalVolumeFiles([]string{compose}, ""); err == nil {
		t.Fatal("interpolated volume key must not be resolved by guessing")
	}
}

func TestParseExternalVolumeFilesInvalidStringFlagFailsClosed(t *testing.T) {
	for _, value := range []string{`"1"`, `"0"`, `"garbage"`, `" true "`} {
		t.Run(value, func(t *testing.T) {
			dir := t.TempDir()
			compose := dir + "/compose.yaml"
			if err := os.WriteFile(compose, []byte("volumes:\n  pgdata:\n    external: "+value+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := parseExternalVolumeFiles([]string{compose}, ""); err == nil {
				t.Fatalf("invalid external boolean %s must not be coerced false", value)
			}
		})
	}
}

func TestParseExternalVolumeFilesFalseAliasesAreNotExternal(t *testing.T) {
	for _, value := range []string{"false", "no", "off", `"False"`} {
		t.Run(value, func(t *testing.T) {
			dir := t.TempDir()
			compose := dir + "/compose.yaml"
			if err := os.WriteFile(compose, []byte("volumes:\n  pgdata:\n    external: "+value+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := parseExternalVolumeFiles([]string{compose}, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 0 {
				t.Fatalf("false external alias %s produced external volumes %v", value, got)
			}
		})
	}
}

func TestParseExternalVolumeFilesInvalidObjectExternalNameFailsClosed(t *testing.T) {
	dir := t.TempDir()
	compose := dir + "/compose.yaml"
	if err := os.WriteFile(compose, []byte(`volumes:
  pgdata:
    external:
      name: 1
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseExternalVolumeFiles([]string{compose}, ""); err == nil {
		t.Fatal("non-string object-form external name must not be guessed")
	}
}

func TestParseExternalVolumeFilesConflictingObjectExternalNameFailsClosed(t *testing.T) {
	dir := t.TempDir()
	base := dir + "/compose.yaml"
	override := dir + "/compose.override.yaml"
	if err := os.WriteFile(base, []byte(`volumes:
  pgdata:
    external:
      name: basevol
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(override, []byte(`volumes:
  pgdata:
    external:
      name: othervol
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseExternalVolumeFiles([]string{base, override}, ""); err == nil {
		t.Fatal("conflicting object-form external names must not be guessed")
	}
}

func TestParseExternalVolumeFilesUnsupportedExternalTypeFailsClosed(t *testing.T) {
	dir := t.TempDir()
	compose := dir + "/compose.yaml"
	if err := os.WriteFile(compose, []byte(`volumes:
  pgdata:
    external: 1
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseExternalVolumeFiles([]string{compose}, ""); err == nil {
		t.Fatal("unsupported external attribute type must not authorize deletion")
	}
}

func TestParseExternalVolumeFilesIncludeFailsClosed(t *testing.T) {
	dir := t.TempDir()
	compose := dir + "/compose.yaml"
	if err := os.WriteFile(compose, []byte(`include:
  - volumes.yaml
volumes:
  pgdata:
    external: true
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseExternalVolumeFiles([]string{compose}, ""); err == nil {
		t.Fatal("include directives must not authorize deletion from an incomplete fallback model")
	}
}

func TestParseExternalVolumeFilesStringFlag(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(dir+"/compose.yaml", []byte(`volumes:
  arch:
    external: ${USE_EXT:-true}
    name: myarch
`), 0o644)
	got, err := parseExternalVolumeFiles([]string{dir + "/compose.yaml"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !got["myarch"] {
		t.Errorf("string-valued external flag not honored: %v", got)
	}
}

// Regression for nested defaults: the matching close brace is found by
// depth, and the selected default is itself expanded — truncating either
// leaves a name matching nothing docker holds.
func TestInterpolateEnvNestedDefaults(t *testing.T) {
	dir := t.TempDir()
	env := dir + "/.env"
	os.WriteFile(env, []byte("INNER=deep\n"), 0o644)
	cases := map[string]string{
		"${UNSET:-${INNER}}":          "deep",
		"${UNSET:-${ALSO_UNSET:-x}}":  "x",
		"${INNER:-fallback}":          "deep",
		"${UNSET:-pre_${INNER}_post}": "pre_deep_post",
	}
	for in, want := range cases {
		got, err := interpolateEnv(in, []string{env}, false, "")
		if err != nil {
			t.Errorf("interpolateEnv(%q): %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("interpolateEnv(%q) = %q, want %q", in, got, want)
		}
	}
}

// Regression for YAML 1.1 boolean aliases: compose accepts yes/on/y as true
// for external, so the fallback must honor them or an override using those
// values silently clears externality and the volume is deleted.
func TestParseExternalVolumeFilesAliases(t *testing.T) {
	dir := t.TempDir()
	for _, alias := range []string{"yes", "on", `"yes"`, `"on"`} {
		p := dir + "/compose.yaml"
		os.WriteFile(p, []byte("volumes:\n  arch:\n    external: "+alias+"\n    name: vol_"+strings.NewReplacer(`"`, "").Replace(alias)+"\n"), 0o644)
		got, err := parseExternalVolumeFiles([]string{p}, "")
		if err != nil {
			t.Fatal(err)
		}
		want := "vol_" + strings.Trim(alias, `"`)
		if !got[want] {
			t.Errorf("alias %q not honored as external: %v", alias, got)
		}
	}
}

func TestParseContainerIDs(t *testing.T) {
	got := parseContainerIDs(" abc123\n\ndef456 \r\n")
	want := []string{"abc123", "def456"}
	if len(got) != len(want) {
		t.Fatalf("parseContainerIDs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("parseContainerIDs = %v, want %v", got, want)
		}
	}
}

func TestProjectContainerArgsRunningFilter(t *testing.T) {
	all := strings.Join(projectContainerArgs("mythic", false), " ")
	if all != "-p mythic ps -a -q" {
		t.Fatalf("all-container args = %q", all)
	}
	running := strings.Join(projectContainerArgs("mythic", true), " ")
	if running != "-p mythic ps -a --status running -q" {
		t.Fatalf("running-container args = %q", running)
	}
}

func TestProjectArgsIncludeProfilesBeforeProject(t *testing.T) {
	m := NewComposeManagerWithProfiles("", "", []string{"runtime"})
	got := strings.Join(m.projectArgs("redteam", "/checkout"), " ")
	want := "--profile runtime -p redteam -f /checkout"
	if got != want {
		t.Fatalf("projectArgs = %q, want %q", got, want)
	}
}

func TestProjectArgsWithoutProfilesKeepLegacyOrder(t *testing.T) {
	m := NewComposeManager("", "")
	got := strings.Join(m.projectArgs("mythic", "/checkout"), " ")
	want := "-p mythic -f /checkout"
	if got != want {
		t.Fatalf("projectArgs = %q, want %q", got, want)
	}
}

func TestParseContainerStates(t *testing.T) {
	out := `{"ID":"abc123","Names":"adaptix-server-runtime","Labels":"com.docker.compose.project=redteam,com.docker.compose.service=adaptix-server-runtime","State":"running","Status":"Up 2 minutes"}
{"ID":"def456","Names":"adaptix-builder","Labels":"com.docker.compose.project=redteam,com.docker.compose.service=server-ext-builder","State":"exited","Status":"Exited (0)"}
`
	states, err := parseContainerStates(out)
	if err != nil {
		t.Fatalf("parseContainerStates: %v", err)
	}
	if len(states) != 2 {
		t.Fatalf("len(states) = %d, want 2", len(states))
	}
	if states[0].ID != "abc123" || states[0].Name != "adaptix-server-runtime" || states[0].Service != "adaptix-server-runtime" || states[0].State != "running" {
		t.Errorf("first state decoded incorrectly: %+v", states[0])
	}
	if states[1].Service != "server-ext-builder" || states[1].Status != "Exited (0)" {
		t.Errorf("second state decoded incorrectly: %+v", states[1])
	}
}

func TestParseContainerStatesRejectsMalformedJSON(t *testing.T) {
	if _, err := parseContainerStates("{not-json}\n"); err == nil {
		t.Fatal("malformed docker output must surface an error")
	}
}

// Regression for the Adaptix lifecycle command shape: build and one-shot
// extraction must carry both the explicit project and the build profile. If
// either is dropped, c4 manages a different Compose project or starts the
// wrong class of service.
func TestProfiledLifecycleCommandsShellOutWithProfile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake docker executable uses a POSIX shell script")
	}
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "docker.log")
	fakeDocker := filepath.Join(binDir, "docker")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$C4_DOCKER_LOG\"\nexit 0\n"
	if err := os.WriteFile(fakeDocker, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("C4_DOCKER_LOG", logPath)

	checkout := filepath.Join(dir, "checkout")
	if err := os.MkdirAll(checkout, 0o700); err != nil {
		t.Fatal(err)
	}
	composePath := filepath.Join(checkout, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	m := NewComposeManagerWithProfiles("", "", []string{"build-server-ext"})
	if err := m.Build(context.Background(), "redteam", checkout); err != nil {
		t.Fatalf("Build: %v", err)
	}
	if err := m.UpOnce(context.Background(), "redteam", checkout); err != nil {
		t.Fatalf("UpOnce: %v", err)
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "compose --profile build-server-ext -p redteam -f " + composePath + " build\n" +
		"compose --profile build-server-ext -p redteam -f " + composePath + " up --abort-on-container-exit\n"
	if string(data) != want {
		t.Fatalf("docker invocations = %q, want %q", data, want)
	}
}

func TestServiceVolumeSourceReadsEffectiveComposeModel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake docker executable uses a POSIX shell script")
	}
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	fakeDocker := filepath.Join(binDir, "docker")
	script := `#!/bin/sh
cat <<'YAML'
services:
  adaptix-server-runtime:
    volumes:
      - type: bind
        source: /operator/superseded.yaml
        target: /app/profile.yaml
        read_only: true
      - type: bind
        source: /operator/profile.yaml
        target: /app/profile.yaml
        read_only: true
YAML
`
	if err := os.WriteFile(fakeDocker, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	checkout := filepath.Join(dir, "checkout")
	if err := os.MkdirAll(checkout, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "docker-compose.yml"), []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	m := NewComposeManagerWithProfiles("", "", []string{"runtime"})
	source, err := m.ServiceVolumeSource(context.Background(), "redteam", checkout, "adaptix-server-runtime", "/app/profile.yaml")
	if err != nil {
		t.Fatalf("ServiceVolumeSource: %v", err)
	}
	if source != "/operator/profile.yaml" {
		t.Fatalf("ServiceVolumeSource = %q", source)
	}
	if _, err := m.ServiceVolumeSource(context.Background(), "redteam", checkout, "adaptix-server-runtime", "/missing"); err == nil {
		t.Fatal("missing target must fail closed")
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

// installFakeDocker puts a shell-script docker CLI first in PATH. It records
// each invocation, serves project volumes from state/volumes, clears that file
// on volume rm, and serves state/config.yaml for compose config.
func installFakeDocker(t *testing.T) (stateDir, logPath string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fake docker requires a POSIX shell")
	}
	binDir := t.TempDir()
	stateDir = t.TempDir()
	logPath = filepath.Join(stateDir, "calls.log")
	script := `#!/bin/sh
log=` + shellQuote(logPath) + `
state=` + shellQuote(stateDir) + `
echo "$*" >> "$log"
case "$*" in
  volume\ ls*)
    if [ -f "$state/volumes" ]; then cat "$state/volumes"; fi
    ;;
  volume\ rm*)
    : > "$state/volumes"
    ;;
  *config\ --no-env-resolution)
    cat "$state/config.yaml"
    ;;
  inspect*)
    cat "$state/mounts.json"
    ;;
esac
`
	dockerPath := filepath.Join(binDir, "docker")
	if err := os.WriteFile(dockerPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "config.yaml"), []byte("volumes: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return stateDir, logPath
}

func dockerCalls(t *testing.T, logPath string) []string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line != "" {
			calls = append(calls, line)
		}
	}
	return calls
}

func countDockerCalls(calls []string, prefix string) int {
	n := 0
	for _, call := range calls {
		if strings.HasPrefix(call, prefix) {
			n++
		}
	}
	return n
}

func TestRemoveRetiredVolumesSkipsComposeConfigWhenNoneRemain(t *testing.T) {
	stateDir, logPath := installFakeDocker(t)
	m := NewComposeManager("", "")

	remaining, err := m.RemoveRetiredVolumes(context.Background(), "mythic", filepath.Join(stateDir, "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 0 {
		t.Fatalf("remaining = %v, want none", remaining)
	}
	calls := dockerCalls(t, logPath)
	if got := countDockerCalls(calls, "volume ls"); got != 1 {
		t.Fatalf("volume ls calls = %d, want 1: %v", got, calls)
	}
	if countDockerCalls(calls, "compose") != 0 {
		t.Fatalf("compose model resolved although no volumes remained: %v", calls)
	}
}

func TestRemoveRetiredVolumesRemovesManagedRetiredVolume(t *testing.T) {
	stateDir, logPath := installFakeDocker(t)
	if err := os.WriteFile(filepath.Join(stateDir, "volumes"), []byte("mythic_retired\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := NewComposeManager("", "")

	remaining, err := m.RemoveRetiredVolumes(context.Background(), "mythic", filepath.Join(stateDir, "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 0 {
		t.Fatalf("remaining = %v, want none", remaining)
	}
	calls := dockerCalls(t, logPath)
	if got := countDockerCalls(calls, "volume rm"); got != 1 {
		t.Fatalf("volume rm calls = %d, want 1: %v", got, calls)
	}
	if got := countDockerCalls(calls, "volume ls"); got != 2 {
		t.Fatalf("volume ls calls = %d, want 2 after removal: %v", got, calls)
	}
}

func TestRemoveRetiredVolumesSkipsSecondListWhenAllExternal(t *testing.T) {
	stateDir, logPath := installFakeDocker(t)
	if err := os.WriteFile(filepath.Join(stateDir, "volumes"), []byte("mythic_archive\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	configYAML := "volumes:\n  archive:\n    external: true\n    name: mythic_archive\n"
	if err := os.WriteFile(filepath.Join(stateDir, "config.yaml"), []byte(configYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	m := NewComposeManager("", "")

	remaining, err := m.RemoveRetiredVolumes(context.Background(), "mythic", filepath.Join(stateDir, "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 0 {
		t.Fatalf("remaining = %v, want external volumes excluded", remaining)
	}
	calls := dockerCalls(t, logPath)
	if got := countDockerCalls(calls, "volume rm"); got != 0 {
		t.Fatalf("external volume removal attempted: %v", calls)
	}
	if got := countDockerCalls(calls, "volume ls"); got != 1 {
		t.Fatalf("volume ls calls = %d, want 1 without mutation: %v", got, calls)
	}
}

func TestServiceVolumeSourceDecodesRenderedDollarEscaping(t *testing.T) {
	stateDir, _ := installFakeDocker(t)
	configYAML := `services:
  adaptix-server-runtime:
    volumes:
      - type: bind
        source: /operator/$$profiles/profile.yaml
        target: /app/profile.yaml
`
	if err := os.WriteFile(filepath.Join(stateDir, "config.yaml"), []byte(configYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	m := NewComposeManagerWithProfiles("", "", []string{"runtime"})
	source, err := m.ServiceVolumeSource(context.Background(), "redteam", filepath.Join(stateDir, "compose.yaml"), "adaptix-server-runtime", "/app/profile.yaml")
	if err != nil {
		t.Fatalf("ServiceVolumeSource: %v", err)
	}
	want := "/operator/$profiles/profile.yaml"
	if source != want {
		t.Fatalf("ServiceVolumeSource = %q, want %q", source, want)
	}
}

func TestContainerMountSourceReadsInspectedContainer(t *testing.T) {
	stateDir, _ := installFakeDocker(t)
	mounts := `[{"Type":"bind","Source":"/operator/current.yaml","Destination":"/app/profile.yaml","Mode":"ro","RW":false}]`
	if err := os.WriteFile(filepath.Join(stateDir, "mounts.json"), []byte(mounts), 0o600); err != nil {
		t.Fatal(err)
	}
	m := NewComposeManager("", "")
	source, err := m.ContainerMountSource(context.Background(), "container-id", "/app/profile.yaml")
	if err != nil {
		t.Fatalf("ContainerMountSource: %v", err)
	}
	if source != "/operator/current.yaml" {
		t.Fatalf("ContainerMountSource = %q", source)
	}
	if _, err := m.ContainerMountSource(context.Background(), "container-id", "/missing"); err == nil {
		t.Fatal("missing inspected mount must fail closed")
	}
}
