package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return fi.Mode().Perm()
}

func TestSetCreatesPrivateFileAndDir(t *testing.T) {
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)

	dir := filepath.Join(t.TempDir(), ".c4")
	path := filepath.Join(dir, "c4.toml")

	if err := Set(path, "mythic.hasura_secret", "s3cret"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got := mode(t, path); got != 0o600 {
		t.Errorf("file mode = %o, want 600", got)
	}
	if got := mode(t, dir); got != 0o700 {
		t.Errorf("dir mode = %o, want 700", got)
	}
}

func TestSetTightensExistingFileAndKeepsOtherKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c4.toml")
	existing := "[mythic]\nhost = \"192.0.2.5\"\napi_port = 9443\n\n[docker]\nsocket = \"/run/docker.sock\"\n"
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Set(path, "mythic.hasura_secret", "s3cret"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got := mode(t, path); got != 0o600 {
		t.Errorf("file mode = %o, want 600", got)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Mythic.HasuraSecret != "s3cret" {
		t.Errorf("hasura_secret = %q", cfg.Mythic.HasuraSecret)
	}
	if cfg.Mythic.Host != "192.0.2.5" || cfg.Mythic.APIPort != 9443 || cfg.Docker.Socket != "/run/docker.sock" {
		t.Errorf("existing keys were dropped: %+v", cfg)
	}
}

func TestSetRejectsUnreadableConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c4.toml")
	bad := "[mythic\nhost = "
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Set(path, "mythic.host", "x"); err == nil {
		t.Fatal("Set succeeded on a malformed config")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != bad {
		t.Errorf("malformed config was overwritten: %q", got)
	}
}

func TestEnsurePrivateFileTightensExistingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c4.toml")
	if err := os.WriteFile(path, []byte("[mythic]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivateFile(path); err != nil {
		t.Fatalf("EnsurePrivateFile: %v", err)
	}
	if got := mode(t, path); got != 0o600 {
		t.Fatalf("file mode = %o, want 600", got)
	}
}

func TestEnsurePrivateFilePreservesOwnerReadOnlyConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c4.toml")
	if err := os.WriteFile(path, []byte("[mythic]\n"), 0o400); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivateFile(path); err != nil {
		t.Fatalf("EnsurePrivateFile: %v", err)
	}
	if got := mode(t, path); got != 0o400 {
		t.Fatalf("private read-only file mode = %o, want unchanged 400", got)
	}
}

func TestEnsurePrivateDirTightensExistingDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "providers")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivateDir(dir); err != nil {
		t.Fatalf("EnsurePrivateDir: %v", err)
	}
	if got := mode(t, dir); got != 0o700 {
		t.Fatalf("dir mode = %o, want 700", got)
	}
}

func TestEnsurePrivateDirDoesNotChmodSymlinkTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a filesystem symlink")
	}
	base := t.TempDir()
	target := filepath.Join(base, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "providers")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePrivateDir(link); err == nil {
		t.Fatal("symlink to a permissive directory must not be accepted silently")
	}
	if got := mode(t, target); got != 0o755 {
		t.Fatalf("symlink target mode changed to %o", got)
	}
}

func TestInitCreatesPrivateFileAndDirs(t *testing.T) {
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)

	dir := filepath.Join(t.TempDir(), ".c4")
	path := filepath.Join(dir, "c4.toml")
	if err := Init(path); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if got := mode(t, path); got != 0o600 {
		t.Errorf("file mode = %o, want 600", got)
	}
	for _, d := range []string{dir, filepath.Join(dir, "providers")} {
		if got := mode(t, d); got != 0o700 {
			t.Errorf("%s mode = %o, want 700", d, got)
		}
	}
}

func TestInitTightensPreexistingDefaultDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".c4")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Init(filepath.Join(dir, "c4.toml")); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if got := mode(t, dir); got != 0o700 {
		t.Fatalf("default config dir mode = %o, want 700", got)
	}
}

func TestInitDoesNotTightenCustomDirNamedC4(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".c4")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := Init(filepath.Join(dir, "operator.toml")); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if got := mode(t, dir); got != 0o750 {
		t.Fatalf("custom config dir mode changed to %o", got)
	}
	if got := mode(t, filepath.Join(dir, "providers")); got != 0o700 {
		t.Fatalf("providers mode = %o, want 700", got)
	}
}

func TestInitThroughDefaultSymlinkTargetPreservesSharedDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a filesystem symlink")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	target := filepath.Join(t.TempDir(), "team-state")
	if err := os.Mkdir(target, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, ".c4")); err != nil {
		t.Fatal(err)
	}

	if err := Init(filepath.Join(target, "operator.toml")); err != nil {
		t.Fatalf("Init through direct target path: %v", err)
	}
	if got := mode(t, target); got != 0o750 {
		t.Fatalf("shared symlink target mode changed to %o", got)
	}
}

func TestInitThroughHomeAliasStillGuardsSymlinkedDefaultDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses filesystem symlinks")
	}
	base := t.TempDir()
	realHome := filepath.Join(base, "real-home")
	if err := os.Mkdir(realHome, 0o700); err != nil {
		t.Fatal(err)
	}
	homeAlias := filepath.Join(base, "home-alias")
	if err := os.Symlink(realHome, homeAlias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", homeAlias)
	shared := filepath.Join(base, "team-state")
	if err := os.Mkdir(shared, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, filepath.Join(realHome, ".c4")); err != nil {
		t.Fatal(err)
	}

	configPath := filepath.Join(realHome, ".c4", "c4.toml")
	err := Init(configPath)
	if err == nil {
		t.Fatal("Init wrote through a permissive symlinked default state directory reached by a home alias")
	}
	if _, statErr := os.Lstat(configPath); !os.IsNotExist(statErr) {
		t.Fatalf("config exists after refused initialization: %v", statErr)
	}
	if got := mode(t, shared); got != 0o770 {
		t.Fatalf("shared symlink target mode changed to %o", got)
	}
}

func TestInitThroughSeparateSymlinkToSameTargetIsCustom(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses filesystem symlinks")
	}
	base := t.TempDir()
	home := filepath.Join(base, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	shared := filepath.Join(base, "team-state")
	if err := os.Mkdir(shared, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, filepath.Join(home, ".c4")); err != nil {
		t.Fatal(err)
	}

	customParent := filepath.Join(base, "custom")
	if err := os.Mkdir(customParent, 0o700); err != nil {
		t.Fatal(err)
	}
	customLink := filepath.Join(customParent, ".c4")
	if err := os.Symlink(shared, customLink); err != nil {
		t.Fatal(err)
	}
	if err := Init(filepath.Join(customLink, "operator.toml")); err != nil {
		t.Fatalf("separate custom symlink must not inherit the default-path symlink refusal: %v", err)
	}
	if got := mode(t, shared); got != 0o770 {
		t.Fatalf("shared symlink target mode changed to %o", got)
	}
}

func TestInitDoesNotLexicallyTreatSymlinkParentTraversalAsDefault(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses filesystem symlinks")
	}
	base := t.TempDir()
	home := filepath.Join(base, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	target := filepath.Join(base, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, "link")); err != nil {
		t.Fatal(err)
	}
	customState := filepath.Join(base, ".c4")
	if err := os.Mkdir(customState, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(customState, 0o750); err != nil {
		t.Fatal(err)
	}

	rawConfig := filepath.Join(home, "link") + string(filepath.Separator) + ".." + string(filepath.Separator) + ".c4" + string(filepath.Separator) + "operator.toml"
	if err := Init(rawConfig); err != nil {
		t.Fatalf("kernel-order custom state path must not be blocked as default: %v", err)
	}
	if got := mode(t, customState); got != 0o750 {
		t.Fatalf("custom state directory mode changed to %o", got)
	}
}

func TestInitKernelDefaultThroughSymlinkParentTraversalStillGuarded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses filesystem symlinks")
	}
	base := t.TempDir()
	home := filepath.Join(base, "home")
	homeChild := filepath.Join(home, "child")
	if err := os.MkdirAll(homeChild, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	outside := filepath.Join(base, "outside")
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(homeChild, filepath.Join(outside, "link")); err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(base, "team-state")
	if err := os.Mkdir(shared, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, filepath.Join(home, ".c4")); err != nil {
		t.Fatal(err)
	}

	rawConfig := filepath.Join(outside, "link") + string(filepath.Separator) + ".." + string(filepath.Separator) + ".c4" + string(filepath.Separator) + "operator.toml"
	if err := Init(rawConfig); err == nil {
		t.Fatal("kernel-order path to symlinked default .c4 succeeded")
	}
	if _, err := os.Lstat(filepath.Join(shared, "operator.toml")); !os.IsNotExist(err) {
		t.Fatalf("config file exists through shared default symlink: %v", err)
	}
	if got := mode(t, shared); got != 0o770 {
		t.Fatalf("shared symlink target mode changed to %o", got)
	}
}

func TestInitBareFilenameInsideDefaultDirTightensIt(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	stateDir := filepath.Join(home, ".c4")
	if err := os.MkdirAll(stateDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stateDir, 0o750); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Chdir(stateDir)

	if err := Init("operator.toml"); err != nil {
		t.Fatalf("bare filename inside default state dir: %v", err)
	}
	if got := mode(t, stateDir); got != 0o700 {
		t.Fatalf("default state directory mode = %o, want 700", got)
	}
}

func TestInitDotTerminatedDefaultDirStillTightensIt(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	stateDir := filepath.Join(home, ".c4")
	if err := os.MkdirAll(stateDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stateDir, 0o750); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)

	rawConfig := stateDir + string(filepath.Separator) + "." + string(filepath.Separator) + "operator.toml"
	if err := Init(rawConfig); err != nil {
		t.Fatalf("dot-terminated default state dir: %v", err)
	}
	if got := mode(t, stateDir); got != 0o700 {
		t.Fatalf("default state directory mode = %o, want 700", got)
	}
}

func TestSetFollowsSymlinkTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.toml")
	if err := os.WriteFile(target, []byte("[mythic]\nhost = \"192.0.2.5\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "c4.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	if err := Set(link, "mythic.hasura_secret", "s3cret"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	fi, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Error("symlink was replaced with a regular file")
	}
	cfg, err := Load(target)
	if err != nil {
		t.Fatalf("Load target: %v", err)
	}
	if cfg.Mythic.HasuraSecret != "s3cret" || cfg.Mythic.Host != "192.0.2.5" {
		t.Errorf("target not updated through symlink: %+v", cfg.Mythic)
	}
}

func TestSetFallsBackWhenDirNotWritable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("directory permissions do not constrain root")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "c4.toml")
	if err := os.WriteFile(path, []byte("[mythic]\nhost = \"192.0.2.5\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })

	if err := Set(path, "mythic.hasura_secret", "s3cret"); err != nil {
		t.Fatalf("Set with non-writable dir: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Mythic.HasuraSecret != "s3cret" || cfg.Mythic.Host != "192.0.2.5" {
		t.Errorf("config not updated in place: %+v", cfg.Mythic)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != FileMode {
		t.Errorf("mode = %o, want %o", fi.Mode().Perm(), FileMode)
	}
}

func TestSetWritesTOMLForJSONPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "c4.json")
	if err := Set(path, "mythic.hasura_secret", "s3cret"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 0 && data[0] == '{' {
		t.Errorf("config written as JSON, not TOML: %s", data)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Mythic.HasuraSecret != "s3cret" {
		t.Errorf("round-trip failed: %+v", cfg.Mythic)
	}
}

func TestSetRefusesNonRegularTarget(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can clobber device nodes; the guard still refuses but skip to be safe")
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "c4.toml")
	if err := os.Symlink(os.DevNull, link); err != nil {
		t.Fatal(err)
	}
	err := Set(link, "mythic.hasura_secret", "s3cret")
	if err == nil {
		t.Fatal("expected refusal to write through symlink to device node")
	}
	if !strings.Contains(err.Error(), "non-regular") {
		t.Fatalf("expected the file-type guard to refuse, got: %v", err)
	}
	fi, serr := os.Stat(os.DevNull)
	if serr != nil {
		t.Fatal(serr)
	}
	if fi.Mode().IsRegular() {
		t.Error("os.DevNull was replaced with a regular file")
	}
}

func TestLoadExpandsTildeInPaths(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "c4.toml")
	content := "[mythic]\nlocal_path = \"~/Tools/c2/mythic\"\ndata_dir = \"~/mythic-data\"\n\n[adaptix]\nlocal_path = \"~/Tools/c2/adaptix\"\n\n[sliver]\nroot_dir = \"~/sliver-root\"\nlog_path = \"~/sliver-root/sliver.log\"\n\n[docker]\nsocket = \"unix:///var/run/docker.sock\"\ncompose_dir = \"~/compose\"\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := map[string]string{
		cfg.Mythic.LocalPath:  filepath.Join(home, "Tools", "c2", "mythic"),
		cfg.Mythic.DataDir:    filepath.Join(home, "mythic-data"),
		cfg.Adaptix.LocalPath: filepath.Join(home, "Tools", "c2", "adaptix"),
		cfg.Sliver.RootDir:    filepath.Join(home, "sliver-root"),
		cfg.Sliver.LogPath:    filepath.Join(home, "sliver-root", "sliver.log"),
		cfg.Docker.ComposeDir: filepath.Join(home, "compose"),
		cfg.Defaults.DataDir:  filepath.Join(home, ".c4", "data"),
	}
	for got, w := range want {
		if got != w {
			t.Errorf("path = %q, want %q", got, w)
		}
	}
	if cfg.Docker.Socket != "unix:///var/run/docker.sock" {
		t.Errorf("socket = %q", cfg.Docker.Socket)
	}
}

func TestDefaultConfigIncludesLoopbackSliverDaemon(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Sliver.BinaryPath != "sliver-server" {
		t.Errorf("Sliver binary = %q", cfg.Sliver.BinaryPath)
	}
	if cfg.Sliver.Host != "127.0.0.1" || cfg.Sliver.Port != 31337 {
		t.Errorf("Sliver listener = %s:%d", cfg.Sliver.Host, cfg.Sliver.Port)
	}
	if !filepath.IsAbs(cfg.Sliver.RootDir) || !filepath.IsAbs(cfg.Sliver.LogPath) {
		t.Errorf("Sliver paths are not absolute: root=%q log=%q", cfg.Sliver.RootDir, cfg.Sliver.LogPath)
	}
}

func TestDefaultConfigWithoutHomeDoesNotUseWorkingDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("home resolution differs on Windows")
	}
	t.Setenv("HOME", "")
	cfg := DefaultConfig()
	for name, path := range map[string]string{
		"defaults.data_dir":  cfg.Defaults.DataDir,
		"mythic.local_path":  cfg.Mythic.LocalPath,
		"mythic.data_dir":    cfg.Mythic.DataDir,
		"adaptix.local_path": cfg.Adaptix.LocalPath,
		"sliver.root_dir":    cfg.Sliver.RootDir,
		"sliver.log_path":    cfg.Sliver.LogPath,
		"docker.compose_dir": cfg.Docker.ComposeDir,
	} {
		if path != "" {
			t.Errorf("%s = %q, want empty fail-closed path", name, path)
		}
	}
}

func TestExpandPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"~/x":                         filepath.Join(home, "x"),
		"~":                           home,
		"/abs/path":                   "/abs/path",
		"rel/path":                    "rel/path",
		"unix:///var/run/docker.sock": "unix:///var/run/docker.sock",
	}
	for in, want := range cases {
		got, err := ExpandPath(in)
		if err != nil {
			t.Errorf("ExpandPath(%q): %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ExpandPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInitConfigIncludesAdaptixSection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c4.toml")
	if err := Init(path); err != nil {
		t.Fatalf("Init: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "[adaptix]\n") || !strings.Contains(string(data), "local_path = \"~/Tools/c2/adaptix\"") {
		t.Fatalf("initialized config missing Adaptix section: %s", data)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load initialized config: %v", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Adaptix.LocalPath != filepath.Join(home, "Tools", "c2", "adaptix") {
		t.Fatalf("adaptix local_path = %q", cfg.Adaptix.LocalPath)
	}
}
