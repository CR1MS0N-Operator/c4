package adaptix

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/docker"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
)

type fakeCompose struct {
	calls           []string
	containers      []string
	volumes         []string
	containerStates []docker.ContainerState

	buildErr        error
	upOnceErr       error
	upErr           error
	downErr         error
	stopErr         error
	projectErr      error
	volumesErr      error
	statesErr       error
	externalVolumes map[string]bool
	externalErr     error
	volumeSource    string
	volumeSourceErr error
	mountSource     string
	mountSourceErr  error

	keepContainersAfterDown bool
}

func (f *fakeCompose) Build(_ context.Context, name, composeFile string) error {
	f.calls = append(f.calls, "build:"+name+":"+composeFile)
	return f.buildErr
}

func (f *fakeCompose) UpOnce(_ context.Context, name, composeFile string) error {
	f.calls = append(f.calls, "up-once:"+name+":"+composeFile)
	return f.upOnceErr
}

func (f *fakeCompose) Up(_ context.Context, name, composeFile string) error {
	f.calls = append(f.calls, "up:"+name+":"+composeFile)
	return f.upErr
}

func (f *fakeCompose) Down(_ context.Context, name, composeFile string, removeVolumes bool) error {
	call := "down:" + name + ":" + composeFile
	if removeVolumes {
		call += ":volumes"
	}
	f.calls = append(f.calls, call)
	if f.downErr == nil && !f.keepContainersAfterDown {
		f.containers = nil
	}
	return f.downErr
}

func (f *fakeCompose) Stop(_ context.Context, name, composeFile string) error {
	f.calls = append(f.calls, "stop:"+name+":"+composeFile)
	return f.stopErr
}

func (f *fakeCompose) ProjectContainers(_ context.Context, name string) ([]string, error) {
	f.calls = append(f.calls, "containers:"+name)
	return f.containers, f.projectErr
}

func (f *fakeCompose) ProjectVolumes(_ context.Context, name string) ([]string, error) {
	f.calls = append(f.calls, "volumes:"+name)
	return f.volumes, f.volumesErr
}

func (f *fakeCompose) ExternalVolumes(_ context.Context, name, composeFile string) (map[string]bool, error) {
	f.calls = append(f.calls, "external:"+name+":"+composeFile)
	return f.externalVolumes, f.externalErr
}

func (f *fakeCompose) ServiceVolumeSource(_ context.Context, name, composeFile, service, target string) (string, error) {
	f.calls = append(f.calls, "volume-source:"+name+":"+service+":"+target)
	if f.volumeSourceErr != nil {
		return "", f.volumeSourceErr
	}
	if f.volumeSource != "" {
		return f.volumeSource, nil
	}
	return filepath.Join(composeFile, "AdaptixServer", "server-dist", "profile.yaml"), nil
}

func (f *fakeCompose) ContainerMountSource(_ context.Context, containerID, target string) (string, error) {
	f.calls = append(f.calls, "mount-source:"+containerID+":"+target)
	if f.mountSourceErr != nil {
		return "", f.mountSourceErr
	}
	if f.mountSource == "" {
		return "", errors.New("mount not found")
	}
	return f.mountSource, nil
}

func (f *fakeCompose) ProjectContainerStates(_ context.Context, name string) ([]docker.ContainerState, error) {
	f.calls = append(f.calls, "states:"+name)
	return f.containerStates, f.statesErr
}

func checkout(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte("name: AdaptixC2\nservices: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func testProvider(path string, builder, runtime *fakeCompose) *AdaptixProvider {
	return &AdaptixProvider{
		name:    "adaptix-test",
		cfg:     config.AdaptixConfig{LocalPath: path},
		builder: builder,
		runtime: runtime,
	}
}

func writeBuildArtifacts(t *testing.T, checkoutPath string) string {
	t.Helper()
	dist := filepath.Join(checkoutPath, "AdaptixServer", "server-dist")
	if err := os.MkdirAll(filepath.Join(dist, "extenders"), 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"adaptixserver": "#!/bin/sh\n",
		"profile.yaml":  "Teamserver:\n  interface: \"0.0.0.0\"\n  port: 4321\n  password: \"test-operator-password\"\n",
		"404page.html":  "not found\n",
		"ssl_gen.sh":    "#!/bin/sh\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dist, name), []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return dist
}

func TestDeployLifecycleBuildsThenStartsRuntime(t *testing.T) {
	path := checkout(t)
	writeBuildArtifacts(t, path)
	builder := &fakeCompose{}
	runtime := &fakeCompose{}
	p := testProvider(path, builder, runtime)

	if err := p.Deploy(context.Background()); err != nil {
		t.Fatalf("Deploy: %v", err)
	}

	wantBuild := []string{
		"build:adaptix-test:" + path,
		"up-once:adaptix-test:" + path,
		"down:adaptix-test:" + path,
	}
	if !reflect.DeepEqual(builder.calls, wantBuild) {
		t.Fatalf("builder calls = %v, want %v", builder.calls, wantBuild)
	}
	wantRuntime := []string{
		"volume-source:adaptix-test:adaptix-server-runtime:/app/profile.yaml",
		"build:adaptix-test:" + path,
		"up:adaptix-test:" + path,
	}
	if !reflect.DeepEqual(runtime.calls, wantRuntime) {
		t.Fatalf("runtime calls = %v, want %v", runtime.calls, wantRuntime)
	}
}

func TestDeployLifecycleDoesNotStartRuntimeWhenBuildFails(t *testing.T) {
	path := checkout(t)
	builder := &fakeCompose{buildErr: errors.New("compile failed")}
	runtime := &fakeCompose{}
	p := testProvider(path, builder, runtime)

	err := p.Deploy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "build Adaptix") {
		t.Fatalf("Deploy error = %v", err)
	}
	if len(runtime.calls) != 0 {
		t.Fatalf("runtime was started after build failure: %v", runtime.calls)
	}
}

// Regression: a failed artifact extraction must still tear down the one-shot
// builder project before returning the error.
func TestDeployLifecycleCleansBuilderAfterExtractionFailure(t *testing.T) {
	path := checkout(t)
	builder := &fakeCompose{upOnceErr: errors.New("extract failed")}
	runtime := &fakeCompose{}
	p := testProvider(path, builder, runtime)

	err := p.Deploy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "extract Adaptix") {
		t.Fatalf("Deploy error = %v", err)
	}
	want := []string{
		"build:adaptix-test:" + path,
		"up-once:adaptix-test:" + path,
		"down:adaptix-test:" + path,
	}
	if !reflect.DeepEqual(builder.calls, want) {
		t.Fatalf("builder calls = %v, want cleanup %v", builder.calls, want)
	}
	if len(runtime.calls) != 0 {
		t.Fatalf("runtime was started after extraction failure: %v", runtime.calls)
	}
}

// Regression for upstream's extraction command ending in "|| true": missing
// runtime-image inputs must fail the deploy before the runtime starts.
func TestDeployLifecycleRejectsMissingArtifactsBeforeRuntime(t *testing.T) {
	path := checkout(t)
	builder := &fakeCompose{}
	runtime := &fakeCompose{}
	p := testProvider(path, builder, runtime)

	err := p.Deploy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "required artifact") {
		t.Fatalf("Deploy error = %v", err)
	}
	if len(runtime.calls) != 0 {
		t.Fatalf("runtime was started without extracted artifacts: %v", runtime.calls)
	}
}

func TestDeployLifecycleRejectsInvalidGeneratedProfile(t *testing.T) {
	path := checkout(t)
	dist := writeBuildArtifacts(t, path)
	if err := os.WriteFile(filepath.Join(dist, "profile.yaml"), []byte("Teamserver:\n  interface: \"0.0.0.0\"\n  port: 70000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	builder := &fakeCompose{}
	runtime := &fakeCompose{}
	p := testProvider(path, builder, runtime)

	err := p.Deploy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "invalid Teamserver.port") {
		t.Fatalf("Deploy error = %v", err)
	}
	for _, call := range runtime.calls {
		if strings.HasPrefix(call, "build:") || strings.HasPrefix(call, "up:") {
			t.Fatalf("runtime was started with an invalid generated profile: %v", runtime.calls)
		}
	}
}

func TestDeployLifecycleRejectsProfileWithoutCredentials(t *testing.T) {
	path := checkout(t)
	dist := writeBuildArtifacts(t, path)
	if err := os.WriteFile(filepath.Join(dist, "profile.yaml"), []byte("Teamserver:\n  interface: \"0.0.0.0\"\n  port: 4321\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := testProvider(path, &fakeCompose{}, &fakeCompose{})

	err := p.Deploy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "does not configure any teamserver credentials") {
		t.Fatalf("Deploy error = %v", err)
	}
}

func TestDeployLifecycleRejectsUpstreamDefaultCredentials(t *testing.T) {
	path := checkout(t)
	dist := writeBuildArtifacts(t, path)
	profile := "Teamserver:\n  interface: \"0.0.0.0\"\n  port: 4321\n  password: \"pass\"\n  operators:\n    operator1: \"pass1\"\n"
	if err := os.WriteFile(filepath.Join(dist, "profile.yaml"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	builder := &fakeCompose{}
	runtime := &fakeCompose{}
	p := testProvider(path, builder, runtime)

	err := p.Deploy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "default teamserver password") {
		t.Fatalf("Deploy error = %v", err)
	}
	for _, call := range runtime.calls {
		if strings.HasPrefix(call, "build:") || strings.HasPrefix(call, "up:") {
			t.Fatalf("runtime was started with upstream default credentials: %v", runtime.calls)
		}
	}
}

func TestStartLifecycleUsesRuntimeWithoutRebuild(t *testing.T) {
	path := checkout(t)
	writeBuildArtifacts(t, path)
	builder := &fakeCompose{}
	runtime := &fakeCompose{}
	p := testProvider(path, builder, runtime)

	if err := p.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(builder.calls) != 0 {
		t.Fatalf("start rebuilt Adaptix: %v", builder.calls)
	}
	want := []string{"volume-source:adaptix-test:adaptix-server-runtime:/app/profile.yaml", "up:adaptix-test:" + path}
	if !reflect.DeepEqual(runtime.calls, want) {
		t.Fatalf("runtime calls = %v, want %v", runtime.calls, want)
	}
}

func TestStopLifecycleRequiresExistingProject(t *testing.T) {
	path := checkout(t)
	builder := &fakeCompose{}
	runtime := &fakeCompose{}
	p := testProvider(path, builder, runtime)

	err := p.Stop(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no Adaptix runtime in compose project") {
		t.Fatalf("Stop error = %v", err)
	}
	for _, call := range runtime.calls {
		if strings.HasPrefix(call, "stop:") {
			t.Fatalf("stop called for an absent project: %v", runtime.calls)
		}
	}
}

func TestStopLifecycleStopsExistingProject(t *testing.T) {
	path := checkout(t)
	builder := &fakeCompose{}
	runtime := &fakeCompose{
		containers:      []string{"container-id"},
		containerStates: []docker.ContainerState{{Service: RuntimeService}},
	}
	p := testProvider(path, builder, runtime)

	if err := p.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	want := []string{"states:adaptix-test", "stop:adaptix-test:" + path}
	if !reflect.DeepEqual(runtime.calls, want) {
		t.Fatalf("runtime calls = %v, want %v", runtime.calls, want)
	}
}

func TestDestroyLifecycleRequiresExistingProject(t *testing.T) {
	path := checkout(t)
	builder := &fakeCompose{}
	runtime := &fakeCompose{}
	p := testProvider(path, builder, runtime)

	err := p.Destroy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "nothing was destroyed") {
		t.Fatalf("Destroy error = %v", err)
	}
	for _, call := range runtime.calls {
		if strings.HasPrefix(call, "down:") {
			t.Fatalf("down called for an absent project: %v", runtime.calls)
		}
	}
}

// Regression for Compose profiles: destroy must bring down both build and
// runtime profiles because an inactive-profile container survives a down for
// the other profile and can keep the shared project network alive.
func TestDestroyLifecycleRemovesAllProfilesAndRetiredVolumes(t *testing.T) {
	path := checkout(t)
	builder := &fakeCompose{}
	runtime := &fakeCompose{
		containers:      []string{"container-id"},
		containerStates: []docker.ContainerState{{Service: RuntimeService}},
	}
	p := testProvider(path, builder, runtime)

	if err := p.Destroy(context.Background()); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	wantBuilder := []string{
		"down:adaptix-test:" + path + ":volumes",
		"external:adaptix-test:" + path,
	}
	if !reflect.DeepEqual(builder.calls, wantBuilder) {
		t.Fatalf("builder calls = %v, want %v", builder.calls, wantBuilder)
	}
	wantRuntime := []string{
		"states:adaptix-test",
		"down:adaptix-test:" + path + ":volumes",
		"containers:adaptix-test",
		"external:adaptix-test:" + path,
		"volumes:adaptix-test",
	}
	if !reflect.DeepEqual(runtime.calls, wantRuntime) {
		t.Fatalf("runtime calls = %v, want %v", runtime.calls, wantRuntime)
	}
}

func TestDestroyLifecycleRejectsContainersLeftBehind(t *testing.T) {
	path := checkout(t)
	builder := &fakeCompose{keepContainersAfterDown: true}
	runtime := &fakeCompose{
		containers:              []string{"container-id"},
		containerStates:         []docker.ContainerState{{Service: RuntimeService}},
		keepContainersAfterDown: true,
	}
	p := testProvider(path, builder, runtime)

	err := p.Destroy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "containers still present") {
		t.Fatalf("Destroy error = %v", err)
	}
	for _, call := range runtime.calls {
		if strings.HasPrefix(call, "remove-retired:") {
			t.Fatalf("volume cleanup ran although containers survived: %v", runtime.calls)
		}
	}
}

func TestDestroyLifecycleRejectsVolumesLeftBehind(t *testing.T) {
	path := checkout(t)
	builder := &fakeCompose{}
	runtime := &fakeCompose{
		containers:      []string{"container-id"},
		containerStates: []docker.ContainerState{{Service: RuntimeService}},
		volumes:         []string{"orphaned"},
	}
	p := testProvider(path, builder, runtime)

	err := p.Destroy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "non-external volumes remain") {
		t.Fatalf("Destroy error = %v", err)
	}
}

func TestStatusLifecycleMatchesOnlyRuntimeService(t *testing.T) {
	path := checkout(t)
	builder := &fakeCompose{}
	runtime := &fakeCompose{containerStates: []docker.ContainerState{
		{Name: "adaptix-builder", Service: "server-ext-builder", State: "running", Status: "Up"},
		{Name: "adaptix-runtime", Service: RuntimeService, State: "exited", Status: "Exited (0)"},
	}}
	p := testProvider(path, builder, runtime)

	status, err := p.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !status.Deployed || status.Status != provider.StatusStopped {
		t.Fatalf("Status = %+v, want deployed stopped runtime", status)
	}
	if !strings.Contains(status.Message, "adaptix-runtime") {
		t.Fatalf("Status ignored runtime container state: %q", status.Message)
	}
}

func TestStatusLifecycleReportsRunningRuntime(t *testing.T) {
	path := checkout(t)
	builder := &fakeCompose{}
	runtime := &fakeCompose{containerStates: []docker.ContainerState{
		{Name: "adaptix-runtime", Service: RuntimeService, State: "running", Status: "Up"},
	}}
	p := testProvider(path, builder, runtime)

	status, err := p.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !status.Deployed || status.Status != provider.StatusRunning {
		t.Fatalf("Status = %+v, want deployed running", status)
	}
}

func TestStatusWithAddressReusesProjectInventory(t *testing.T) {
	path := checkout(t)
	profile := filepath.Join(path, "operator-profile.yaml")
	if err := os.WriteFile(profile, []byte("Teamserver:\n  interface: \"127.0.0.1\"\n  port: 8443\n  password: \"override-password\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runtime := &fakeCompose{
		containerStates: []docker.ContainerState{{ID: "runtime-container", Name: "adaptix-runtime", Service: RuntimeService, State: "running"}},
		mountSource:     profile,
	}
	p := testProvider(path, &fakeCompose{}, runtime)

	status, err := p.StatusWithAddress(context.Background())
	if err != nil {
		t.Fatalf("StatusWithAddress: %v", err)
	}
	if status.Address != "127.0.0.1:8443" {
		t.Fatalf("Address = %q, want mounted profile address", status.Address)
	}
	statesCalls := 0
	mountCalls := 0
	for _, call := range runtime.calls {
		if strings.HasPrefix(call, "states:") {
			statesCalls++
		}
		if strings.HasPrefix(call, "mount-source:") {
			mountCalls++
		}
	}
	if statesCalls != 1 || mountCalls != 1 {
		t.Fatalf("runtime calls = %v, want one project inventory and one mount inspection", runtime.calls)
	}
}

func TestStatusDoesNotResolveAddress(t *testing.T) {
	path := checkout(t)
	runtime := &fakeCompose{
		containerStates: []docker.ContainerState{{ID: "runtime-container", Name: "adaptix-runtime", Service: RuntimeService, State: "running"}},
		mountSourceErr:  errors.New("mount inspection must not run"),
	}
	p := testProvider(path, &fakeCompose{}, runtime)

	status, err := p.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.Address != "" {
		t.Fatalf("Status unexpectedly resolved address %q", status.Address)
	}
	for _, call := range runtime.calls {
		if strings.HasPrefix(call, "mount-source:") {
			t.Fatalf("Status resolved the runtime mount: %v", runtime.calls)
		}
	}
}

func TestStatusLifecycleReportsAbsentProject(t *testing.T) {
	path := checkout(t)
	p := testProvider(path, &fakeCompose{}, &fakeCompose{})

	status, err := p.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.Deployed || status.Status != provider.StatusStopped {
		t.Fatalf("Status = %+v, want undeployed stopped", status)
	}
}

func TestAddressPrefersGeneratedProfile(t *testing.T) {
	path := checkout(t)
	sourceDir := filepath.Join(path, "AdaptixServer")
	distDir := filepath.Join(sourceDir, "server-dist")
	if err := os.MkdirAll(distDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "profile.yaml"), []byte("Teamserver:\n  interface: \"127.0.0.1\"\n  port: 1111\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(distDir, "profile.yaml"), []byte("Teamserver:\n  interface: \"0.0.0.0\"\n  port: 4321\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	p := testProvider(path, &fakeCompose{}, &fakeCompose{})
	if got := p.Address(); got != "0.0.0.0:4321" {
		t.Fatalf("Address = %q, want generated profile address", got)
	}
}

func TestAddressFallsBackToSourceProfile(t *testing.T) {
	path := checkout(t)
	sourceDir := filepath.Join(path, "AdaptixServer")
	if err := os.MkdirAll(sourceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "profile.yaml"), []byte("Teamserver:\n  interface: \"::\"\n  port: 8443\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	p := testProvider(path, &fakeCompose{}, &fakeCompose{})
	if got := p.Address(); got != "[::]:8443" {
		t.Fatalf("Address = %q, want source profile address", got)
	}
}

func TestLifecycleRejectsCheckoutWithoutComposeFile(t *testing.T) {
	path := t.TempDir()
	p := testProvider(path, &fakeCompose{}, &fakeCompose{})

	if err := p.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "Compose file") {
		t.Fatalf("Start error = %v", err)
	}
	if err := p.Destroy(context.Background()); err == nil || !strings.Contains(err.Error(), "Compose file") {
		t.Fatalf("Destroy error = %v", err)
	}
}

func TestProjectExistsValidatesCheckout(t *testing.T) {
	builder := &fakeCompose{}
	runtime := &fakeCompose{}
	p := testProvider(t.TempDir(), builder, runtime)

	if _, err := p.ProjectExists(context.Background()); err == nil || !strings.Contains(err.Error(), "does not contain a Docker Compose file") {
		t.Fatalf("ProjectExists error = %v", err)
	}
	if len(runtime.calls) != 0 {
		t.Fatalf("Docker queried despite invalid checkout: %v", runtime.calls)
	}
}

func TestStartLifecycleRejectsUpstreamDefaultCredentials(t *testing.T) {
	path := checkout(t)
	dist := writeBuildArtifacts(t, path)
	profile := "Teamserver:\n  interface: \"0.0.0.0\"\n  port: 4321\n  password: \"pass\"\n"
	if err := os.WriteFile(filepath.Join(dist, "profile.yaml"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	runtime := &fakeCompose{}
	p := testProvider(path, &fakeCompose{}, runtime)

	err := p.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "refusing to start Adaptix runtime") {
		t.Fatalf("Start error = %v", err)
	}
	for _, call := range runtime.calls {
		if strings.HasPrefix(call, "up:") {
			t.Fatalf("runtime started with default credentials: %v", runtime.calls)
		}
	}
}

func TestStartLifecycleValidatesOverriddenProfileMount(t *testing.T) {
	path := checkout(t)
	dist := writeBuildArtifacts(t, path)
	if err := os.Remove(filepath.Join(dist, "profile.yaml")); err != nil {
		t.Fatal(err)
	}
	override := filepath.Join(path, "operator-profile.yaml")
	if err := os.WriteFile(override, []byte("Teamserver:\n  interface: \"127.0.0.1\"\n  port: 4321\n  password: \"unique-override-password\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runtime := &fakeCompose{volumeSource: override}
	p := testProvider(path, &fakeCompose{}, runtime)

	if err := p.Start(context.Background()); err != nil {
		t.Fatalf("Start with valid overridden profile mount: %v", err)
	}
}

func TestStartLifecycleFailsClosedWhenEffectiveProfileMissing(t *testing.T) {
	path := checkout(t)
	writeBuildArtifacts(t, path)
	runtime := &fakeCompose{volumeSource: filepath.Join(path, "missing-profile.yaml")}
	p := testProvider(path, &fakeCompose{}, runtime)

	err := p.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "read effective Adaptix runtime profile") {
		t.Fatalf("Start error = %v", err)
	}
	for _, call := range runtime.calls {
		if strings.HasPrefix(call, "up:") {
			t.Fatalf("runtime started without its effective profile: %v", runtime.calls)
		}
	}
}

func TestStartLifecycleFailsClosedWhenProfileMountCannotResolve(t *testing.T) {
	path := checkout(t)
	writeBuildArtifacts(t, path)
	runtime := &fakeCompose{volumeSourceErr: errors.New("config invalid")}
	p := testProvider(path, &fakeCompose{}, runtime)

	err := p.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "resolve effective Adaptix runtime profile mount") {
		t.Fatalf("Start error = %v", err)
	}
	for _, call := range runtime.calls {
		if strings.HasPrefix(call, "up:") {
			t.Fatalf("runtime started without validating its effective profile: %v", runtime.calls)
		}
	}
}

func TestDestroyLifecyclePreservesBuilderOnlyExternalVolume(t *testing.T) {
	path := checkout(t)
	builder := &fakeCompose{externalVolumes: map[string]bool{"archive": true}}
	runtime := &fakeCompose{
		containers:      []string{"container-id"},
		containerStates: []docker.ContainerState{{Service: RuntimeService}},
		volumes:         []string{"archive"},
	}
	p := testProvider(path, builder, runtime)

	if err := p.Destroy(context.Background()); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
}

func TestProjectExistsIgnoresVolumesAndForeignContainers(t *testing.T) {
	path := checkout(t)
	runtime := &fakeCompose{
		volumes:         []string{"foreign-volume"},
		containerStates: []docker.ContainerState{{Service: "postgres"}},
	}
	p := testProvider(path, &fakeCompose{}, runtime)

	exists, err := p.ProjectExists(context.Background())
	if err != nil {
		t.Fatalf("ProjectExists: %v", err)
	}
	if exists {
		t.Fatal("ProjectExists treated foreign namespace resources as Adaptix ownership")
	}
}

func TestRuntimeAddressUsesOverriddenProfileMount(t *testing.T) {
	path := checkout(t)
	dist := writeBuildArtifacts(t, path)
	if err := os.WriteFile(filepath.Join(dist, "profile.yaml"), []byte("Teamserver:\n  interface: \"0.0.0.0\"\n  port: 4321\n  password: \"generated-password\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	override := filepath.Join(path, "operator-profile.yaml")
	if err := os.WriteFile(override, []byte("Teamserver:\n  interface: \"127.0.0.1\"\n  port: 8443\n  password: \"override-password\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runtime := &fakeCompose{
		containerStates: []docker.ContainerState{{ID: "runtime-container", Service: RuntimeService}},
		mountSource:     override,
	}
	p := testProvider(path, &fakeCompose{}, runtime)

	if got := p.RuntimeAddress(context.Background()); got != "127.0.0.1:8443" {
		t.Fatalf("RuntimeAddress = %q, want overridden mount", got)
	}
}

func TestRuntimeAddressUsesRunningContainerMountNotStagedComposeChange(t *testing.T) {
	path := checkout(t)
	current := filepath.Join(path, "current-profile.yaml")
	next := filepath.Join(path, "next-profile.yaml")
	if err := os.WriteFile(current, []byte("Teamserver:\n  interface: \"127.0.0.1\"\n  port: 4321\n  password: \"current-password\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(next, []byte("Teamserver:\n  interface: \"127.0.0.1\"\n  port: 8443\n  password: \"next-password\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runtime := &fakeCompose{
		containerStates: []docker.ContainerState{{ID: "runtime-container", Service: RuntimeService}},
		mountSource:     current,
		volumeSource:    next,
	}
	p := testProvider(path, &fakeCompose{}, runtime)

	if got := p.RuntimeAddress(context.Background()); got != "127.0.0.1:4321" {
		t.Fatalf("RuntimeAddress = %q, want running container mount", got)
	}
}
