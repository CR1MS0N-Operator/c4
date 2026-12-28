package detect

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/CR1MS0N-Operator/c4/pkg/provider"
)

func TestCheckInstallPaths_EmptyToolsDir(t *testing.T) {
	r := &Runner{homeDir: t.TempDir()}
	results := r.checkInstallPaths()
	if len(results) != 0 {
		t.Errorf("got %d results, want 0", len(results))
	}
	if results == nil {
		t.Error("checkInstallPaths() returned nil, want empty slice")
	}
}

func TestCheckInstallPaths_MythicDetected(t *testing.T) {
	home := t.TempDir()
	toolsDir := filepath.Join(home, "Tools", "c2", "mythic")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	r := &Runner{homeDir: home}
	results := r.checkInstallPaths()

	found := false
	for _, res := range results {
		if res.Name == "mythic" && res.Type == provider.TypeMythic {
			found = true
			if res.Confidence != 0.9 {
				t.Errorf("Confidence = %f, want 0.9", res.Confidence)
			}
		}
	}
	if !found {
		t.Fatal("mythic not detected in install paths")
	}
}

func TestCheckInstallPaths_MultipleC2s(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"mythic", "sliver", "havoc"} {
		dir := filepath.Join(home, "Tools", "c2", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	r := &Runner{homeDir: home}
	results := r.checkInstallPaths()

	names := make(map[string]bool)
	for _, res := range results {
		names[res.Name] = true
	}

	for _, expected := range []string{"mythic", "sliver", "havoc"} {
		if !names[expected] {
			t.Errorf("%s not detected", expected)
		}
	}
}

func TestCheckInstallPaths_UnknownC2WithComposeFile(t *testing.T) {
	home := t.TempDir()
	unknownDir := filepath.Join(home, "Tools", "c2", "custom-c2")
	if err := os.MkdirAll(unknownDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unknownDir, "docker-compose.yml"), []byte("version: '3'"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := &Runner{homeDir: home}
	results := r.checkInstallPaths()

	found := false
	for _, res := range results {
		if res.Name == "custom-c2" && res.Type == provider.TypeExec {
			found = true
			if res.Confidence != 0.5 {
				t.Errorf("Confidence = %f, want 0.5", res.Confidence)
			}
		}
	}
	if !found {
		t.Fatal("custom-c2 not detected as exec type")
	}
}

func TestCheckExecProviders_EmptyDir(t *testing.T) {
	r := &Runner{homeDir: t.TempDir()}
	results := r.checkExecProviders()
	if len(results) != 0 {
		t.Errorf("got %d results, want 0", len(results))
	}
	if results == nil {
		t.Error("checkExecProviders() returned nil, want empty slice")
	}
}

func TestCheckExecProviders_WithConfigs(t *testing.T) {
	home := t.TempDir()
	provDir := filepath.Join(home, ".c4", "providers")
	if err := os.MkdirAll(provDir, 0o755); err != nil {
		t.Fatal(err)
	}

	yamlPath := filepath.Join(provDir, "test-c2.yaml")
	if err := os.WriteFile(yamlPath, []byte(`name: test-c2`), 0o600); err != nil {
		t.Fatal(err)
	}

	r := &Runner{homeDir: home}
	results := r.checkExecProviders()

	found := false
	for _, res := range results {
		if res.Name == "test-c2" && res.Type == provider.TypeExec {
			found = true
			if res.Confidence != 1.0 {
				t.Errorf("Confidence = %f, want 1.0", res.Confidence)
			}
		}
	}
	if !found {
		t.Fatal("test-c2 not detected in exec providers")
	}
}

func TestCheckExecProviders_SkipsNonYaml(t *testing.T) {
	home := t.TempDir()
	provDir := filepath.Join(home, ".c4", "providers")
	if err := os.MkdirAll(provDir, 0o755); err != nil {
		t.Fatal(err)
	}

	txtPath := filepath.Join(provDir, "readme.txt")
	if err := os.WriteFile(txtPath, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := &Runner{homeDir: home}
	results := r.checkExecProviders()
	if len(results) != 0 {
		t.Errorf("got %d results for non-YAML files, want 0", len(results))
	}
}

func TestRunAll_EmptySystem(t *testing.T) {
	r := &Runner{homeDir: t.TempDir()}
	results := r.RunAll(context.Background())
	if results == nil {
		t.Fatal("RunAll() returned nil, want empty slice")
	}
}

// TestRunAll_EmptySystemMarshalsToArray pins the reason the empty slice
// matters: `c4 detect --json` must emit [] and not null.
func TestRunAll_EmptySystemMarshalsToArray(t *testing.T) {
	// An empty procDir hides host processes and an empty PATH hides the host
	// docker CLI, so a live C2 daemon on the test machine cannot affect RunAll.
	t.Setenv("PATH", t.TempDir())
	r := &Runner{homeDir: t.TempDir(), procDir: t.TempDir()}
	out, err := json.Marshal(r.RunAll(context.Background()))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(out) != "[]" {
		t.Errorf("RunAll() marshalled to %s, want []", out)
	}
}

// TestSubChecksNeverReturnNil locks the package contract on the error paths:
// a sub-check that cannot run reports zero results, not nil.
func TestSubChecksNeverReturnNil(t *testing.T) {
	r := &Runner{homeDir: t.TempDir()}
	checks := map[string][]DetectionResult{
		"checkInstallPaths":  r.checkInstallPaths(),
		"checkDocker":        r.checkDocker(context.Background()),
		"checkProcesses":     r.checkProcesses(context.Background()),
		"checkExecProviders": r.checkExecProviders(),
	}
	for name, results := range checks {
		if results == nil {
			t.Errorf("%s() returned nil, want empty slice", name)
		}
	}
}

// TestCheckProcesses_ProcMatching verifies that C4-5 matches only exact
// executable names from /proc/<pid>/comm or NUL-delimited argv[0] basename,
// never substrings in arguments or affixed executable names.
func TestCheckProcesses_ProcMatching(t *testing.T) {
	type procEntry struct {
		pid     string
		comm    string
		cmdline string
		asFile  bool
	}
	wantResult := func(name string, typ provider.Type) DetectionResult {
		return DetectionResult{Name: name, Type: typ, Running: true, Confidence: 0.85}
	}

	tests := []struct {
		name    string
		entries []procEntry
		want    []DetectionResult
	}{
		{
			name: "shell and tool arguments do not match",
			entries: []procEntry{
				{pid: "101", comm: "sh\n", cmdline: "sh\x00-c\x00echo sliver-server mythic_server mythic-cli havoc-server havocs-server\x00"},
				{pid: "102", comm: "grep\n", cmdline: "grep\x00sliver-server\x00/var/log/syslog\x00"},
				{pid: "103", comm: "python3\n", cmdline: "/usr/bin/python3\x00/opt/mythic_server.py\x00"},
			},
			want: []DetectionResult{},
		},
		{
			name: "partial and affixed executable names do not match",
			entries: []procEntry{
				{pid: "201", comm: "sliver-server-t\n", cmdline: "/usr/local/bin/sliver-server-test\x00"},
				{pid: "202", comm: "my-sliver-serve\n", cmdline: "/opt/my-sliver-server\x00"},
				{pid: "203", comm: "havoc-server.bk\n", cmdline: "./havoc-server.bak\x00"},
			},
			want: []DetectionResult{},
		},
		{
			name: "non-pid, non-positive pid, and non-directory entries ignored",
			entries: []procEntry{
				{pid: "self", comm: "sliver-server\n"},
				{pid: "0", comm: "sliver-server\n"},
				{pid: "-1", comm: "sliver-server\n"},
				{pid: "301", comm: "sliver-server\n", asFile: true},
				{pid: "302", comm: "", cmdline: ""},
				{pid: "303", cmdline: "/\x00"},
			},
			want: []DetectionResult{},
		},
		{
			name: "exact comm matches all frameworks",
			entries: []procEntry{
				{pid: "401", comm: "mythic_server\n"},
				{pid: "402", comm: "sliver-server\n"},
				{pid: "403", comm: "havoc-server\n"},
			},
			want: []DetectionResult{
				wantResult("mythic", provider.TypeMythic),
				wantResult("sliver", provider.TypeSliver),
				wantResult("havoc", provider.TypeHavoc),
			},
		},
		{
			name: "alternate names mythic-cli and havocs-server match",
			entries: []procEntry{
				{pid: "501", comm: "mythic-cli\n"},
				{pid: "502", comm: "havocs-server\n"},
			},
			want: []DetectionResult{
				wantResult("mythic", provider.TypeMythic),
				wantResult("havoc", provider.TypeHavoc),
			},
		},
		{
			name: "argv0 basename matches full, relative, and spaced paths",
			entries: []procEntry{
				{pid: "601", cmdline: "/opt/My Tools/sliver-server\x00daemon\x00"},
				{pid: "602", cmdline: "./mythic_server\x00"},
				{pid: "603", cmdline: "/usr/local/bin/havoc-server\x00--config\x00/etc/havoc.yml\x00"},
			},
			want: []DetectionResult{
				wantResult("mythic", provider.TypeMythic),
				wantResult("sliver", provider.TypeSliver),
				wantResult("havoc", provider.TypeHavoc),
			},
		},
		{
			name: "duplicate matches collapse in deterministic order",
			entries: []procEntry{
				{pid: "701", comm: "havocs-server\n", cmdline: "/opt/havocs-server\x00"},
				{pid: "702", comm: "mythic-cli\n", cmdline: "/opt/mythic_server\x00"},
				{pid: "703", comm: "mythic_server\n"},
				{pid: "704", comm: "sliver-server\n", cmdline: "/opt/sliver-server\x00daemon\x00"},
			},
			want: []DetectionResult{
				wantResult("mythic", provider.TypeMythic),
				wantResult("sliver", provider.TypeSliver),
				wantResult("havoc", provider.TypeHavoc),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			procDir := t.TempDir()
			for _, e := range tc.entries {
				p := filepath.Join(procDir, e.pid)
				if e.asFile {
					if err := os.WriteFile(p, []byte("sliver-server"), 0o600); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if err := os.MkdirAll(p, 0o755); err != nil {
					t.Fatal(err)
				}
				if e.comm != "" {
					if err := os.WriteFile(filepath.Join(p, "comm"), []byte(e.comm), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if e.cmdline != "" {
					if err := os.WriteFile(filepath.Join(p, "cmdline"), []byte(e.cmdline), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}

			r := &Runner{homeDir: t.TempDir(), procDir: procDir}
			got := r.checkProcesses(context.Background())
			if got == nil {
				t.Fatal("checkProcesses() returned nil, want empty slice")
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("checkProcesses() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestCheckProcesses_PSCommFallback verifies the non-/proc ps -eo comm= parser
// handles Linux basenames and macOS full paths (including spaces) without
// matching partial names or blank/root entries.
func TestCheckProcesses_PSCommFallback(t *testing.T) {
	psOut := `
systemd
kworker/R-rcu_g
/
.
my-sliver-server
sliver-server-wrapper
/usr/local/bin/sliver-server
/Applications/C2 Tools/havoc-server
mythic_server
`
	got := matchProcessNames(parsePSCommOutput(psOut))
	want := []DetectionResult{
		{Name: "mythic", Type: provider.TypeMythic, Running: true, Confidence: 0.85},
		{Name: "sliver", Type: provider.TypeSliver, Running: true, Confidence: 0.85},
		{Name: "havoc", Type: provider.TypeHavoc, Running: true, Confidence: 0.85},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("matchProcessNames(parsePSCommOutput(...)) = %+v, want %+v", got, want)
	}
}

// TestCheckProcesses_DoesNotMatchShellArgs reproduces the C4-4 false positive
// with a real child shell whose command-line arguments name every C2 binary.
func TestCheckProcesses_DoesNotMatchShellArgs(t *testing.T) {
	shPath, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	// An empty PATH hides ps so a failed procDir read cannot fall back to the
	// live host process table. The child blocks on a shell builtin, needing no
	// external binary from PATH.
	t.Setenv("PATH", t.TempDir())
	in, out, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	cmd := exec.Command(shPath, "-c", "read _ # sliver-server mythic_server mythic-cli havoc-server havocs-server")
	cmd.Stdin = in
	if err := cmd.Start(); err != nil {
		_ = in.Close()
		_ = out.Close()
		t.Fatalf("start child shell: %v", err)
	}
	_ = in.Close()
	t.Cleanup(func() {
		_ = out.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	// Mirror only the real child shell's proc entry into a private proc table
	// so a C2 daemon elsewhere on the host cannot skew the assertion.
	livePidDir := filepath.Join("/proc", strconv.Itoa(cmd.Process.Pid))
	procDir := t.TempDir()
	mirrored := map[string][]byte{}
	for _, name := range []string{"comm", "cmdline"} {
		data, err := os.ReadFile(filepath.Join(livePidDir, name))
		if err != nil {
			continue
		}
		mirrored[name] = data
		mirrorDir := filepath.Join(procDir, "1")
		if err := os.MkdirAll(mirrorDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(mirrorDir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmdline := mirrored["cmdline"]
	if len(cmdline) == 0 {
		t.Skip("child /proc cmdline unavailable")
	}
	// Guard against a vacuous pass: the mirrored cmdline must actually carry
	// the C2 names in the child shell's arguments.
	for _, name := range []string{"sliver-server", "mythic_server", "mythic-cli", "havoc-server", "havocs-server"} {
		if !bytes.Contains(cmdline, []byte(name)) {
			t.Fatalf("child cmdline %q does not contain %q", cmdline, name)
		}
	}

	r := &Runner{homeDir: t.TempDir(), procDir: procDir}
	got := r.checkProcesses(context.Background())
	if got == nil {
		t.Fatal("checkProcesses() returned nil, want empty slice")
	}
	if len(got) != 0 {
		t.Errorf("checkProcesses() reported %+v for shell command-line args, want []", got)
	}
}

// TestCheckProcesses_CancelledContext verifies a cancelled context returns an
// empty non-nil slice without scanning processes.
func TestCheckProcesses_CancelledContext(t *testing.T) {
	procDir := t.TempDir()
	pidDir := filepath.Join(procDir, "999")
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pidDir, "comm"), []byte("sliver-server\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	r := &Runner{homeDir: t.TempDir(), procDir: procDir}
	got := r.checkProcesses(ctx)
	if got == nil {
		t.Fatal("checkProcesses() returned nil, want empty slice")
	}
	if len(got) != 0 {
		t.Errorf("checkProcesses() with cancelled context = %+v, want []", got)
	}
}
