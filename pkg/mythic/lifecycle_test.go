package mythic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
)

type fakeComposeBackend struct {
	containers []string
	running    []string
	volumes    []string

	upErr             error
	downErr           error
	stopErr           error
	containersErr     error
	runningErr        error
	volumesErr        error
	removeRetiredErr  error
	remainingVolumes  []string
	upCalls           int
	downCalls         int
	stopCalls         int
	removeRetiredCall int
	lastName          string
	lastFile          string
	removeVolumes     bool
}

func (f *fakeComposeBackend) Up(_ context.Context, name, composeFile string) error {
	f.upCalls++
	f.lastName = name
	f.lastFile = composeFile
	return f.upErr
}

func (f *fakeComposeBackend) Down(_ context.Context, name, composeFile string, removeVolumes bool) error {
	f.downCalls++
	f.lastName = name
	f.lastFile = composeFile
	f.removeVolumes = removeVolumes
	return f.downErr
}

func (f *fakeComposeBackend) Stop(_ context.Context, name, composeFile string) error {
	f.stopCalls++
	f.lastName = name
	f.lastFile = composeFile
	return f.stopErr
}

func (f *fakeComposeBackend) ProjectContainers(_ context.Context, _ string) ([]string, error) {
	return f.containers, f.containersErr
}

func (f *fakeComposeBackend) ProjectRunningContainers(_ context.Context, _ string) ([]string, error) {
	return f.running, f.runningErr
}

func (f *fakeComposeBackend) ProjectVolumes(_ context.Context, _ string) ([]string, error) {
	return f.volumes, f.volumesErr
}

func (f *fakeComposeBackend) RemoveRetiredVolumes(_ context.Context, name, composeFile string) ([]string, error) {
	f.removeRetiredCall++
	f.lastName = name
	f.lastFile = composeFile
	return f.remainingVolumes, f.removeRetiredErr
}

func lifecycleProvider(backend *fakeComposeBackend) *MythicProvider {
	cfg := config.C2Config{LocalPath: "/srv/mythic"}
	return newMythicProviderWithCompose("mythic-test", cfg, backend)
}

func TestDeployAndStartUseComposeUp(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(*MythicProvider) error
	}{
		{name: "deploy", call: func(p *MythicProvider) error { return p.Deploy(context.Background()) }},
		{name: "start", call: func(p *MythicProvider) error { return p.Start(context.Background()) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeComposeBackend{}
			p := lifecycleProvider(backend)
			if err := tc.call(p); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if backend.upCalls != 1 {
				t.Fatalf("Up calls = %d, want 1", backend.upCalls)
			}
			if backend.lastName != "mythic-test" || backend.lastFile != "/srv/mythic" {
				t.Fatalf("Up target = (%q, %q), want (mythic-test, /srv/mythic)", backend.lastName, backend.lastFile)
			}
		})
	}
}

func TestLifecycleRequiresLocalPath(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(*MythicProvider) error
	}{
		{name: "deploy", call: func(p *MythicProvider) error { return p.Deploy(context.Background()) }},
		{name: "start", call: func(p *MythicProvider) error { return p.Start(context.Background()) }},
		{name: "stop", call: func(p *MythicProvider) error { return p.Stop(context.Background()) }},
		{name: "destroy", call: func(p *MythicProvider) error { return p.Destroy(context.Background()) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeComposeBackend{}
			p := newMythicProviderWithCompose("mythic", config.C2Config{}, backend)
			err := tc.call(p)
			if err == nil || !strings.Contains(err.Error(), "mythic.local_path") {
				t.Fatalf("%s error = %v, want mythic.local_path", tc.name, err)
			}
		})
	}
}

func TestDeployPropagatesComposeFailure(t *testing.T) {
	sentinel := errors.New("compose unavailable")
	backend := &fakeComposeBackend{upErr: sentinel}
	err := lifecycleProvider(backend).Deploy(context.Background())
	if !errors.Is(err, sentinel) || !strings.Contains(err.Error(), `mythic-test`) {
		t.Fatalf("Deploy error = %v", err)
	}
}

func TestStopRequiresExistingContainers(t *testing.T) {
	backend := &fakeComposeBackend{}
	err := lifecycleProvider(backend).Stop(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no compose project") {
		t.Fatalf("Stop error = %v, want missing project", err)
	}
	if backend.stopCalls != 0 {
		t.Fatal("compose stop ran for a missing project")
	}
}

func TestStopUsesProjectAndComposeFile(t *testing.T) {
	backend := &fakeComposeBackend{containers: []string{"one", "two"}}
	if err := lifecycleProvider(backend).Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if backend.stopCalls != 1 {
		t.Fatalf("Stop calls = %d, want 1", backend.stopCalls)
	}
	if backend.lastName != "mythic-test" || backend.lastFile != "/srv/mythic" {
		t.Fatalf("Stop target = (%q, %q), want (mythic-test, /srv/mythic)", backend.lastName, backend.lastFile)
	}
}

func TestMythicLifecycleStatusStates(t *testing.T) {
	for _, tc := range []struct {
		name       string
		containers []string
		running    []string
		volumes    []string
		state      LifecycleState
		exists     bool
	}{
		{name: "not deployed", state: LifecycleNotDeployed},
		{name: "volume only", volumes: []string{"pgdata"}, state: LifecycleStopped, exists: true},
		{name: "stopped", containers: []string{"a", "b"}, volumes: []string{"pgdata"}, state: LifecycleStopped, exists: true},
		{name: "degraded", containers: []string{"a", "b", "c"}, running: []string{"a"}, state: LifecycleDegraded, exists: true},
		{name: "running", containers: []string{"a", "b"}, running: []string{"a", "b"}, state: LifecycleRunning, exists: true},
		{name: "status race", containers: []string{"a"}, running: []string{"a", "b"}, state: LifecycleRunning, exists: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeComposeBackend{containers: tc.containers, running: tc.running, volumes: tc.volumes}
			status, err := lifecycleProvider(backend).Status(context.Background())
			if err != nil {
				t.Fatalf("Status: %v", err)
			}
			if status.State != tc.state || status.Exists() != tc.exists {
				t.Fatalf("Status = %+v, want state %s exists %v", status, tc.state, tc.exists)
			}
			if status.Containers != len(tc.containers) || status.Volumes != len(tc.volumes) {
				t.Fatalf("Status counts = %+v", status)
			}
			wantRunning := len(tc.running)
			if wantRunning > len(tc.containers) {
				wantRunning = len(tc.containers)
			}
			if status.Running != wantRunning {
				t.Fatalf("Running = %d, want %d", status.Running, wantRunning)
			}
		})
	}
}

func TestMythicLifecycleStatusErrors(t *testing.T) {
	sentinel := errors.New("docker failed")
	for _, tc := range []struct {
		name    string
		backend *fakeComposeBackend
	}{
		{name: "containers", backend: &fakeComposeBackend{containersErr: sentinel}},
		{name: "running", backend: &fakeComposeBackend{runningErr: sentinel}},
		{name: "volumes", backend: &fakeComposeBackend{volumesErr: sentinel}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := lifecycleProvider(tc.backend).Status(context.Background())
			if !errors.Is(err, sentinel) {
				t.Fatalf("Status error = %v, want %v", err, sentinel)
			}
		})
	}
}

func TestDestroyTearsDownProjectAndRetiredVolumes(t *testing.T) {
	backend := &fakeComposeBackend{
		containers: []string{"a"},
		volumes:    []string{"pgdata"},
	}
	if err := lifecycleProvider(backend).Destroy(context.Background()); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if backend.downCalls != 1 || !backend.removeVolumes {
		t.Fatalf("Down calls/removeVolumes = %d/%v, want 1/true", backend.downCalls, backend.removeVolumes)
	}
	if backend.removeRetiredCall != 1 {
		t.Fatalf("RemoveRetiredVolumes calls = %d, want 1", backend.removeRetiredCall)
	}
	if backend.lastName != "mythic-test" || backend.lastFile != "/srv/mythic" {
		t.Fatalf("teardown target = (%q, %q), want (mythic-test, /srv/mythic)", backend.lastName, backend.lastFile)
	}
}

func TestDestroyAllowsVolumeOnlyProject(t *testing.T) {
	backend := &fakeComposeBackend{volumes: []string{"pgdata"}}
	if err := lifecycleProvider(backend).Destroy(context.Background()); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if backend.downCalls != 1 {
		t.Fatal("Destroy did not tear down a volume-only project")
	}
}

func TestDestroyRefusesMissingProject(t *testing.T) {
	backend := &fakeComposeBackend{}
	err := lifecycleProvider(backend).Destroy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "nothing was destroyed") {
		t.Fatalf("Destroy error = %v, want missing project", err)
	}
	if backend.downCalls != 0 || backend.removeRetiredCall != 0 {
		t.Fatalf("teardown ran for missing project: %+v", backend)
	}
}

func TestDestroyFailsWhenVolumesRemain(t *testing.T) {
	backend := &fakeComposeBackend{
		containers:       []string{"a"},
		remainingVolumes: []string{"orphaned"},
	}
	err := lifecycleProvider(backend).Destroy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "orphaned") {
		t.Fatalf("Destroy error = %v, want remaining volume", err)
	}
}

func TestDestroyPropagatesRetiredVolumeFailure(t *testing.T) {
	sentinel := errors.New("volume model unreadable")
	backend := &fakeComposeBackend{
		containers:       []string{"a"},
		removeRetiredErr: sentinel,
	}
	err := lifecycleProvider(backend).Destroy(context.Background())
	if !errors.Is(err, sentinel) {
		t.Fatalf("Destroy error = %v, want %v", err, sentinel)
	}
}

type blockingStatusBackend struct {
	fakeComposeBackend
	started chan string
	release chan struct{}
}

func (f *blockingStatusBackend) ProjectContainers(_ context.Context, _ string) ([]string, error) {
	f.started <- "containers"
	<-f.release
	return f.containers, nil
}

func (f *blockingStatusBackend) ProjectRunningContainers(_ context.Context, _ string) ([]string, error) {
	f.started <- "running"
	<-f.release
	return f.running, nil
}

func (f *blockingStatusBackend) ProjectVolumes(_ context.Context, _ string) ([]string, error) {
	f.started <- "volumes"
	<-f.release
	return f.volumes, nil
}

func TestDestroyAfterStatusSkipsRepeatedInventory(t *testing.T) {
	sentinel := errors.New("inventory must not be repeated")
	backend := &fakeComposeBackend{containersErr: sentinel, volumesErr: sentinel}
	p := lifecycleProvider(backend)
	status := &LifecycleStatus{State: LifecycleRunning, Containers: 1, Running: 1}

	if err := p.DestroyAfterStatus(context.Background(), status); err != nil {
		t.Fatalf("DestroyAfterStatus: %v", err)
	}
	if backend.downCalls != 1 {
		t.Fatalf("Down calls = %d, want 1", backend.downCalls)
	}
}

func TestDestroyAfterStatusRejectsMissingProject(t *testing.T) {
	backend := &fakeComposeBackend{}
	err := lifecycleProvider(backend).DestroyAfterStatus(context.Background(), &LifecycleStatus{})
	if err == nil || !strings.Contains(err.Error(), "nothing was destroyed") {
		t.Fatalf("DestroyAfterStatus error = %v, want missing project", err)
	}
	if backend.downCalls != 0 {
		t.Fatal("teardown ran without evidence of an existing project")
	}
}

func TestStatusInventoryChecksRunConcurrently(t *testing.T) {
	backend := &blockingStatusBackend{
		fakeComposeBackend: fakeComposeBackend{containers: []string{"abc123"}, running: []string{"abc123"}},
		started:            make(chan string, 3),
		release:            make(chan struct{}),
	}
	p := lifecycleProvider(&backend.fakeComposeBackend)
	// Rebind through the interface-compatible blocking wrapper.
	p = newMythicProviderWithCompose("mythic-test", config.C2Config{LocalPath: "/srv/mythic"}, backend)
	done := make(chan error, 1)
	go func() {
		_, err := p.Status(context.Background())
		done <- err
	}()
	seen := map[string]bool{}
	deadline := time.After(2 * time.Second)
	for len(seen) < 3 {
		select {
		case name := <-backend.started:
			seen[name] = true
		case <-deadline:
			close(backend.release)
			t.Fatalf("status checks did not start concurrently; saw %v", seen)
		}
	}
	close(backend.release)
	if err := <-done; err != nil {
		t.Fatalf("Status: %v", err)
	}
}

func TestDestroyInventoryChecksRunConcurrently(t *testing.T) {
	backend := &blockingStatusBackend{
		fakeComposeBackend: fakeComposeBackend{containers: []string{"abc123"}},
		started:            make(chan string, 3),
		release:            make(chan struct{}),
	}
	p := newMythicProviderWithCompose("mythic-test", config.C2Config{LocalPath: "/srv/mythic"}, backend)
	done := make(chan error, 1)
	go func() {
		done <- p.Destroy(context.Background())
	}()
	seen := map[string]bool{}
	deadline := time.After(2 * time.Second)
	for len(seen) < 2 {
		select {
		case name := <-backend.started:
			seen[name] = true
		case <-deadline:
			close(backend.release)
			t.Fatalf("destroy inventory checks did not start concurrently; saw %v", seen)
		}
	}
	close(backend.release)
	if err := <-done; err != nil {
		t.Fatalf("Destroy: %v", err)
	}
}
