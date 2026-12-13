package cmd

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/mythic"
	"github.com/spf13/cobra"
)

// fakeCompose records calls and lets tests script project existence and
// mount usage.
type fakeCompose struct {
	containers  []string
	volumes     []string
	mountsInUse bool
	// mountSeq, when set, scripts successive MountsInUse answers (the last
	// value repeats), modelling a mount that appears mid-confirmation.
	mountSeq    []bool
	mountCalls  int
	downCalled  bool
	downVolumes bool
	// volumesAfterDown, when non-nil, is what ProjectVolumes reports once
	// Down ran, modelling volumes the current compose file no longer
	// declares. removedVolumes records explicit RemoveVolumes calls.
	volumesAfterDown []string
	removedVolumes   []string
	// externalVolumes scripts docker names the compose model declares
	// external; they must survive teardown.
	externalVolumes         map[string]bool
	destroyCalls            int
	destroyAfterStatusCalls int
}

func (f *fakeCompose) Up(_ context.Context, _, _ string) error   { return nil }
func (f *fakeCompose) Stop(_ context.Context, _, _ string) error { return nil }
func (f *fakeCompose) Down(_ context.Context, _, _ string, removeVolumes bool) error {
	f.downCalled = true
	f.downVolumes = removeVolumes
	return nil
}
func (f *fakeCompose) ProjectContainers(_ context.Context, _ string) ([]string, error) {
	return f.containers, nil
}
func (f *fakeCompose) ProjectVolumes(_ context.Context, _ string) ([]string, error) {
	// down -v only removes volumes the current compose file declares; the
	// fake models that by exposing volumesAfterDown once teardown ran.
	if f.downCalled && f.volumesAfterDown != nil {
		return f.volumesAfterDown, nil
	}
	return f.volumes, nil
}

// RemoveRetiredVolumes mirrors the shared policy: volumes the compose model
// declares external (scripted in externalVolumes) are neither removed nor
// reported remaining.
func (f *fakeCompose) RemoveRetiredVolumes(_ context.Context, _, _ string) ([]string, error) {
	filter := func(volumes []string) []string {
		var out []string
		for _, v := range volumes {
			if !f.externalVolumes[v] {
				out = append(out, v)
			}
		}
		return out
	}
	present := f.volumes
	if f.downCalled && f.volumesAfterDown != nil {
		present = f.volumesAfterDown
	}
	remove := filter(present)
	f.removedVolumes = append(f.removedVolumes, remove...)
	drop := func(volumes []string) []string {
		var kept []string
		for _, v := range volumes {
			drop := false
			for _, r := range remove {
				if v == r {
					drop = true
				}
			}
			if !drop {
				kept = append(kept, v)
			}
		}
		return kept
	}
	f.volumes = drop(f.volumes)
	f.volumesAfterDown = drop(f.volumesAfterDown)
	after := f.volumes
	if f.downCalled && f.volumesAfterDown != nil {
		after = f.volumesAfterDown
	}
	return filter(after), nil
}
func (f *fakeCompose) MountsInUse(_ context.Context, _ string) (bool, error) {
	f.mountCalls++
	if len(f.mountSeq) > 0 {
		i := f.mountCalls - 1
		if i >= len(f.mountSeq) {
			i = len(f.mountSeq) - 1
		}
		return f.mountSeq[i], nil
	}
	return f.mountsInUse, nil
}

func (f *fakeCompose) Status(_ context.Context) (*mythic.LifecycleStatus, error) {
	containers := len(f.containers)
	state := mythic.LifecycleRunning
	if containers == 0 {
		state = mythic.LifecycleStopped
		if len(f.volumes) == 0 {
			state = mythic.LifecycleNotDeployed
		}
	}
	return &mythic.LifecycleStatus{
		State:      state,
		Containers: containers,
		Running:    containers,
		Volumes:    len(f.volumes),
	}, nil
}

func (f *fakeCompose) destroy(ctx context.Context) error {
	if err := f.Down(ctx, "mythic", "/nonexistent", true); err != nil {
		return err
	}
	remaining, err := f.RemoveRetiredVolumes(ctx, "mythic", "/nonexistent")
	if err != nil {
		return err
	}
	if len(remaining) > 0 {
		return fmt.Errorf("volumes still present: %s", strings.Join(remaining, ", "))
	}
	return nil
}

func (f *fakeCompose) Destroy(ctx context.Context) error {
	f.destroyCalls++
	return f.destroy(ctx)
}

func (f *fakeCompose) DestroyAfterStatus(ctx context.Context, _ *mythic.LifecycleStatus) error {
	f.destroyAfterStatusCalls++
	return f.destroy(ctx)
}

func writeDataFile(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mythic.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestDestroyMythicPipedAnswers exercises destroyMythic itself with piped
// confirmation input: the first y confirms the destroy, the second y must
// still be buffered in the same reader for the purge prompt. Guards the
// regression where each prompt built its own bufio.Reader and the first read
// swallowed both piped lines.
func TestDestroyMythicPipedAnswers(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "mythic-data")
	writeDataFile(t, dataDir)

	cc := &fakeCompose{containers: []string{"abc123"}}
	reader := bufio.NewReader(strings.NewReader("y\ny\n"))
	if err := destroyMythic(cc, cc, func() (string, error) { return dataDir, nil }, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if !cc.downCalled || !cc.downVolumes {
		t.Fatalf("down not called with volumes removed: %+v", cc)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Fatal("data directory was not purged: piped second answer was lost")
	}
}

func TestDestroyMythicForceReusesFreshInventory(t *testing.T) {
	cc := &fakeCompose{containers: []string{"abc123"}}
	reader := bufio.NewReader(strings.NewReader(""))
	if err := destroyMythic(cc, cc, func() (string, error) { return filepath.Join(t.TempDir(), "missing"), nil }, "mythic", true, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if cc.destroyAfterStatusCalls != 1 || cc.destroyCalls != 0 {
		t.Fatalf("destroy calls = after-status %d, revalidating %d; want 1/0", cc.destroyAfterStatusCalls, cc.destroyCalls)
	}
}

func TestDestroyMythicConfirmationRevalidatesInventory(t *testing.T) {
	cc := &fakeCompose{containers: []string{"abc123"}}
	reader := bufio.NewReader(strings.NewReader("y\n"))
	if err := destroyMythic(cc, cc, func() (string, error) { return filepath.Join(t.TempDir(), "missing"), nil }, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if cc.destroyCalls != 1 || cc.destroyAfterStatusCalls != 0 {
		t.Fatalf("destroy calls = revalidating %d, after-status %d; want 1/0", cc.destroyCalls, cc.destroyAfterStatusCalls)
	}
}

func TestDestroyMythicPurgeDeclined(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "mythic-data")
	writeDataFile(t, dataDir)

	cc := &fakeCompose{containers: []string{"abc123"}}
	reader := bufio.NewReader(strings.NewReader("y\nn\n"))
	if err := destroyMythic(cc, cc, func() (string, error) { return dataDir, nil }, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if _, err := os.Stat(dataDir); err != nil {
		t.Fatal("data directory was purged despite answering no")
	}
}

// TestDestroyMythicUnterminatedYes covers piped input whose final answer has
// no trailing newline: EOF must not discard it.
func TestDestroyMythicUnterminatedYes(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "mythic-data")
	writeDataFile(t, dataDir)

	cc := &fakeCompose{containers: []string{"abc123"}}
	reader := bufio.NewReader(strings.NewReader("y\ny"))
	if err := destroyMythic(cc, cc, func() (string, error) { return dataDir, nil }, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Fatal("data directory was not purged: unterminated yes was dropped")
	}
}

// TestDestroyMythicNonexistentProject guards the purge-ownership fix: when
// the named project has no containers, nothing is torn down and the data
// directory is never offered for deletion — compose down exiting zero must
// not imply anything was destroyed.
func TestDestroyMythicNonexistentProject(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "mythic-data")
	writeDataFile(t, dataDir)

	cc := &fakeCompose{containers: nil}
	reader := bufio.NewReader(strings.NewReader("y\ny\n"))
	err := destroyMythic(cc, cc, func() (string, error) { return dataDir, nil }, "typo-name", true, reader)
	if err == nil {
		t.Fatal("expected error for nonexistent project, got nil")
	}
	if cc.downCalled {
		t.Fatal("down called for a project with no containers")
	}
	if _, statErr := os.Stat(dataDir); statErr != nil {
		t.Fatal("data directory was purged for a nonexistent project")
	}
}

// TestDestroyMythicPurgeSkippedWhenMounted covers the shared-data-directory
// case: another running installation still mounts the directory, so the
// purge must not even be offered.
func TestDestroyMythicPurgeSkippedWhenMounted(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "mythic-data")
	writeDataFile(t, dataDir)

	cc := &fakeCompose{containers: []string{"abc123"}, mountsInUse: true}
	reader := bufio.NewReader(strings.NewReader("y\ny\n"))
	if err := destroyMythic(cc, cc, func() (string, error) { return dataDir, nil }, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if _, err := os.Stat(dataDir); err != nil {
		t.Fatal("data directory was purged while still mounted by another container")
	}
}

func TestReadAnswerEOFDefaults(t *testing.T) {
	answer, err := readAnswer(bufio.NewReader(strings.NewReader("")))
	if err != nil {
		t.Fatalf("readAnswer: %v", err)
	}
	if isYes(answer) {
		t.Fatal("empty input must not count as confirmation")
	}
}

// TestDestroyMythicLeftoverVolumes covers a project already brought down
// without -v: no containers remain, but its compose-labeled volumes do, so
// destroy must still run down -v instead of reporting no project.
func TestDestroyMythicLeftoverVolumes(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "mythic-data")
	cc := &fakeCompose{volumes: []string{"mythic_postgres"}}
	writeDataFile(t, dataDir)
	// Both prompts get an affirmative answer; the data directory must still
	// survive because leftover volumes alone never prove it belongs to this
	// project.
	reader := bufio.NewReader(strings.NewReader("y\ny\n"))
	if err := destroyMythic(cc, cc, func() (string, error) { return dataDir, nil }, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if !cc.downCalled || !cc.downVolumes {
		t.Fatal("down -v not run for a project with leftover volumes")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "mythic.db")); err != nil {
		t.Fatal("data directory purged on the strength of leftover volumes alone")
	}
}

// TestPurgeRechecksMountsAfterConfirmation covers a container mounting the
// data directory while the purge prompt is open: the post-confirmation
// recheck must keep the data even though the operator answered yes.
func TestPurgeRechecksMountsAfterConfirmation(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "mythic-data")
	writeDataFile(t, dataDir)

	cc := &fakeCompose{containers: []string{"abc123"}, mountSeq: []bool{false, true}}
	reader := bufio.NewReader(strings.NewReader("y\ny\n"))
	if err := destroyMythic(cc, cc, func() (string, error) { return dataDir, nil }, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if cc.mountCalls < 2 {
		t.Fatalf("MountsInUse called %d times, want a recheck after confirmation", cc.mountCalls)
	}
	if _, err := os.Stat(dataDir); err != nil {
		t.Fatal("data directory deleted although it was mounted during confirmation")
	}
}

// TestMythicDataDirResolvesRelative ensures a relative mythic.data_dir is
// made absolute so mount comparison and deletion address the same path.
func TestMythicDataDirResolvesRelative(t *testing.T) {
	wd := t.TempDir()
	t.Chdir(wd)
	old := rootConfig
	rootConfig = &config.Config{}
	rootConfig.Mythic.DataDir = "shared"
	t.Cleanup(func() { rootConfig = old })

	got, err := mythicDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(got) || got != filepath.Join(wd, "shared") {
		t.Fatalf("mythicDataDir = %q, want %q", got, filepath.Join(wd, "shared"))
	}
}

// TestDestroyMythicRemovesRetiredVolumes covers volumes the current compose
// file no longer declares: they still carry the project label, so destroy
// must remove them explicitly after down -v instead of leaving them behind.
func TestDestroyMythicRemovesRetiredVolumes(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "mythic-data")
	cc := &fakeCompose{
		containers:       []string{"abc123"},
		volumes:          []string{"mythic_postgres"},
		volumesAfterDown: []string{"mythic_postgres"},
	}
	reader := bufio.NewReader(strings.NewReader("y\nn\n"))
	if err := destroyMythic(cc, cc, func() (string, error) { return dataDir, nil }, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if len(cc.removedVolumes) != 1 || cc.removedVolumes[0] != "mythic_postgres" {
		t.Fatalf("RemoveVolumes = %v, want [mythic_postgres]", cc.removedVolumes)
	}
}

func TestPurgeRefusesBroadFilesystemLocation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a filesystem symlink")
	}
	link := filepath.Join(t.TempDir(), "tempdir-link")
	if err := os.Symlink(os.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	cc := &fakeCompose{}
	reader := bufio.NewReader(strings.NewReader("y\n"))
	err := purgeMythicData(cc, link, reader)
	if err == nil {
		t.Fatal("purge accepted a symlink to the shared temp directory")
	}
	if !strings.Contains(err.Error(), "broad filesystem location") {
		t.Fatalf("purge error = %v, want broad-location refusal", err)
	}
	if cc.mountCalls != 0 {
		t.Fatalf("mount checks ran before broad-location rejection: %d", cc.mountCalls)
	}
	if _, statErr := os.Lstat(link); statErr != nil {
		t.Fatalf("test symlink missing after purge attempt: %v", statErr)
	}
}

// TestPurgeSkippedForBlankDataDir covers an empty mythic.data_dir: it must
// never turn into the working directory for deletion, even with affirmative
// answers piped in.
func TestPurgeSkippedForBlankDataDir(t *testing.T) {
	wd := t.TempDir()
	writeDataFile(t, wd)
	t.Chdir(wd)

	cc := &fakeCompose{containers: []string{"abc123"}}
	reader := bufio.NewReader(strings.NewReader("y\ny\n"))
	if err := destroyMythic(cc, cc, func() (string, error) { return "", nil }, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wd, "mythic.db")); err != nil {
		t.Fatal("working directory file deleted for a blank mythic.data_dir")
	}
}

// TestMythicDataDirBlankStaysEmpty covers the resolution of an empty
// mythic.data_dir: it stays empty instead of becoming the working directory.
func TestMythicDataDirBlankStaysEmpty(t *testing.T) {
	old := rootConfig
	rootConfig = &config.Config{}
	rootConfig.Mythic.DataDir = ""
	t.Cleanup(func() { rootConfig = old })

	got, err := mythicDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Fatalf("mythicDataDir = %q, want empty", got)
	}
}

// TestMythicDataDirFollowsSymlinkBeforeDotDot covers a configured path whose
// components include a symlink followed by ..: the filesystem follows the
// link before traversing, so the resolution must not collapse the pair
// lexically.
func TestMythicDataDirFollowsSymlinkBeforeDotDot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "releases", "mythic"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "releases", "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "releases", "mythic"), filepath.Join(root, "current")); err != nil {
		t.Fatal(err)
	}

	old := rootConfig
	rootConfig = &config.Config{}
	rootConfig.Mythic.DataDir = root + string(filepath.Separator) + "current" + string(filepath.Separator) + ".." + string(filepath.Separator) + "data"
	t.Cleanup(func() { rootConfig = old })

	got, err := mythicDataDir()
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(filepath.Join(root, "releases", "data"))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("mythicDataDir = %q, want %q (symlink followed before ..)", got, want)
	}
}

// TestDestroyMythicPreservesExternalVolumes covers a volume converted from
// managed to external: it still carries the project label, but the operator
// declared it to survive teardown, so neither removal nor the leftover
// report may include it.
func TestDestroyMythicPreservesExternalVolumes(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "mythic-data")
	cc := &fakeCompose{
		containers:       []string{"abc123"},
		volumes:          []string{"mythic_postgres"},
		volumesAfterDown: []string{"mythic_postgres"},
		externalVolumes:  map[string]bool{"mythic_postgres": true},
	}
	reader := bufio.NewReader(strings.NewReader("y\nn\n"))
	if err := destroyMythic(cc, cc, func() (string, error) { return dataDir, nil }, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if len(cc.removedVolumes) != 0 {
		t.Fatalf("external volume removed: %v", cc.removedVolumes)
	}
}

// TestDestroyResolvesDataDirOnlyAfterTeardown covers an unreadable data
// path: resolution failing must not block the Docker teardown, because the
// purge is optional and local while the compose project is the operator's
// actual target.
func TestDestroyResolvesDataDirOnlyAfterTeardown(t *testing.T) {
	cc := &fakeCompose{containers: []string{"abc123"}}
	resolved := false
	resolver := func() (string, error) {
		resolved = true
		return "", os.ErrPermission
	}
	reader := bufio.NewReader(strings.NewReader("y\n"))
	if err := destroyMythic(cc, cc, resolver, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic must not fail on data path resolution: %v", err)
	}
	if !cc.downCalled {
		t.Fatal("docker teardown blocked by host path resolution")
	}
	if !resolved {
		t.Fatal("purge-eligible branch never resolved the data directory")
	}
}

// TestDestroySkipsResolutionWhenNoContainers covers the volume-only branch:
// with no containers at lookup the purge is never offered, so the data path
// must not even be resolved.
func TestDestroySkipsResolutionWhenNoContainers(t *testing.T) {
	cc := &fakeCompose{volumes: []string{"mythic_postgres"}}
	resolver := func() (string, error) {
		t.Fatal("data directory resolved in volume-only teardown")
		return "", nil
	}
	reader := bufio.NewReader(strings.NewReader("y\n"))
	if err := destroyMythic(cc, cc, resolver, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
}

func TestLifecycleCommandsExposeExecSelectionFlag(t *testing.T) {
	for _, command := range []*cobra.Command{deployCmd, destroyCmd, statusCmd} {
		if command.Flags().Lookup("exec") == nil {
			t.Fatalf("%s does not expose --exec", command.Name())
		}
	}
}

func writeDispatchProvider(t *testing.T, dir, fileName, providerName, marker string) {
	t.Helper()
	content := "type: exec\n" +
		"name: " + strconv.Quote(providerName) + "\n" +
		"start: \"true\"\n" +
		"stop: 'printf stopped > " + marker + "'\n" +
		"timeout: 1\n"
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestExecFlagSelectsCollidingWrapper(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("exec provider dispatch uses POSIX shell commands")
	}
	for _, providerName := range []string{"adaptix", "sliver"} {
		t.Run(providerName, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			providersDir := filepath.Join(home, ".c4", "providers")
			if err := os.MkdirAll(providersDir, 0o700); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(home, providerName+"-wrapper-stopped")
			writeDispatchProvider(t, providersDir, "wrapper.yaml", providerName, marker)

			if err := deployCmd.Flags().Set("exec", "true"); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = deployCmd.Flags().Set("exec", "false") }()
			if err := deployCmd.RunE(deployCmd, []string{providerName}); err != nil {
				t.Fatalf("deploy colliding wrapper: %v", err)
			}

			if err := destroyCmd.Flags().Set("exec", "true"); err != nil {
				t.Fatal(err)
			}
			if err := destroyCmd.Flags().Set("force", "true"); err != nil {
				t.Fatal(err)
			}
			defer func() {
				_ = destroyCmd.Flags().Set("exec", "false")
				_ = destroyCmd.Flags().Set("force", "false")
			}()
			if err := destroyCmd.RunE(destroyCmd, []string{providerName}); err != nil {
				t.Fatalf("destroy colliding wrapper: %v", err)
			}
			if _, err := os.Stat(marker); err != nil {
				t.Fatalf("colliding wrapper was not selected: %v", err)
			}
		})
	}
}

func TestExecDispatchMatchesSlashNamesExactly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("exec provider dispatch uses POSIX shell commands")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	providersDir := filepath.Join(home, ".c4", "providers")
	if err := os.MkdirAll(providersDir, 0o700); err != nil {
		t.Fatal(err)
	}
	workerMarker := filepath.Join(home, "worker-stopped")
	slashMarker := filepath.Join(home, "slash-worker-stopped")
	writeDispatchProvider(t, providersDir, "worker.yaml", "worker", workerMarker)
	writeDispatchProvider(t, providersDir, "slash-worker.yaml", "exec/worker", slashMarker)

	if err := deployCmd.Flags().Set("exec", "true"); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = deployCmd.Flags().Set("exec", "false") }()
	if err := deployCmd.RunE(deployCmd, []string{"exec/worker"}); err != nil {
		t.Fatalf("deploy slash-named wrapper: %v", err)
	}

	if err := destroyCmd.Flags().Set("exec", "true"); err != nil {
		t.Fatal(err)
	}
	if err := destroyCmd.Flags().Set("force", "true"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = destroyCmd.Flags().Set("exec", "false")
		_ = destroyCmd.Flags().Set("force", "false")
	}()
	if err := destroyCmd.RunE(destroyCmd, []string{"exec/worker"}); err != nil {
		t.Fatalf("destroy slash-named wrapper: %v", err)
	}
	if _, err := os.Stat(slashMarker); err != nil {
		t.Fatalf("slash-named wrapper was not selected: %v", err)
	}
	if _, err := os.Stat(workerMarker); !os.IsNotExist(err) {
		t.Fatalf("similarly named worker was selected instead: stat err %v", err)
	}
}
