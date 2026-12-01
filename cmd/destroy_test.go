package cmd

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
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
	return f.volumes, nil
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
	if err := destroyMythic(cc, "/nonexistent", dataDir, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if !cc.downCalled || !cc.downVolumes {
		t.Fatalf("down not called with volumes removed: %+v", cc)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Fatal("data directory was not purged: piped second answer was lost")
	}
}

func TestDestroyMythicPurgeDeclined(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "mythic-data")
	writeDataFile(t, dataDir)

	cc := &fakeCompose{containers: []string{"abc123"}}
	reader := bufio.NewReader(strings.NewReader("y\nn\n"))
	if err := destroyMythic(cc, "/nonexistent", dataDir, "mythic", false, reader); err != nil {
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
	if err := destroyMythic(cc, "/nonexistent", dataDir, "mythic", false, reader); err != nil {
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
	err := destroyMythic(cc, "/nonexistent", dataDir, "typo-name", true, reader)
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
	if err := destroyMythic(cc, "/nonexistent", dataDir, "mythic", false, reader); err != nil {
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
	reader := bufio.NewReader(strings.NewReader("y\n"))
	if err := destroyMythic(cc, "/nonexistent", dataDir, "mythic", false, reader); err != nil {
		t.Fatalf("destroyMythic: %v", err)
	}
	if !cc.downCalled || !cc.downVolumes {
		t.Fatal("down -v not run for a project with leftover volumes")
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
	if err := destroyMythic(cc, "/nonexistent", dataDir, "mythic", false, reader); err != nil {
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
