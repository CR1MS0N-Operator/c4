package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/mythic"
	"github.com/CR1MS0N-Operator/c4/pkg/provider"
)

func TestMythicLifecyclePresentation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   mythic.LifecycleStatus
		state    string
		terminal bool
	}{
		{
			name:     "not deployed falls through to API health",
			status:   mythic.LifecycleStatus{State: mythic.LifecycleNotDeployed},
			state:    "",
			terminal: false,
		},
		{
			name:     "running falls through to API health",
			status:   mythic.LifecycleStatus{State: mythic.LifecycleRunning, Containers: 2, Running: 2},
			state:    "",
			terminal: false,
		},
		{
			name:     "stopped is terminal",
			status:   mythic.LifecycleStatus{State: mythic.LifecycleStopped, Containers: 2},
			state:    "Stopped",
			terminal: true,
		},
		{
			name:     "volume only is terminal",
			status:   mythic.LifecycleStatus{State: mythic.LifecycleStopped, Volumes: 1},
			state:    "Stopped",
			terminal: true,
		},
		{
			name:     "degraded is terminal",
			status:   mythic.LifecycleStatus{State: mythic.LifecycleDegraded, Containers: 3, Running: 1},
			state:    "Degraded",
			terminal: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, message, terminal := mythicLifecyclePresentation(&tc.status)
			if state != tc.state || terminal != tc.terminal {
				t.Fatalf("presentation = (%q, %q, %v)", state, message, terminal)
			}
			if terminal && message == "" {
				t.Fatal("terminal lifecycle state has no explanatory message")
			}
		})
	}
}

func TestMythicURLsUseConfiguredEndpoint(t *testing.T) {
	web, graphQL := mythicURLs(config.C2Config{Host: "2001:db8::10", APIPort: 9443, SSL: true})
	if web != "https://[2001:db8::10]:9443" || graphQL != "https://[2001:db8::10]:9443/graphql/" {
		t.Fatalf("URLs = (%q, %q)", web, graphQL)
	}
	web, _ = mythicURLs(config.C2Config{Host: "mythic.example", APIPort: 8080})
	if web != "http://mythic.example:8080" {
		t.Fatalf("plain HTTP URL = %q", web)
	}
}

func TestMythicComposeNote(t *testing.T) {
	if got := mythicComposeNote(&mythic.LifecycleStatus{State: mythic.LifecycleNotDeployed}); got != "no local Compose project" {
		t.Fatalf("not-deployed note = %q", got)
	}
	got := mythicComposeNote(&mythic.LifecycleStatus{State: mythic.LifecycleRunning, Containers: 3, Running: 2})
	if got != "2/3 containers running" {
		t.Fatalf("running note = %q", got)
	}
}

type fakeMythicStatusProbe struct {
	lifecycle     *mythic.LifecycleStatus
	lifecycleErr  error
	health        *provider.HealthCheckResult
	connectErr    error
	healthErr     error
	connectCalls  int
	lifecycleFunc func(context.Context) (*mythic.LifecycleStatus, error)
	connectFunc   func(context.Context) error
}

func (f *fakeMythicStatusProbe) Status(ctx context.Context) (*mythic.LifecycleStatus, error) {
	if f.lifecycleFunc != nil {
		return f.lifecycleFunc(ctx)
	}
	return f.lifecycle, f.lifecycleErr
}

func (f *fakeMythicStatusProbe) Connect(ctx context.Context) error {
	f.connectCalls++
	if f.connectFunc != nil {
		return f.connectFunc(ctx)
	}
	return f.connectErr
}

func (f *fakeMythicStatusProbe) Health(context.Context) (*provider.HealthCheckResult, error) {
	if f.health != nil || f.healthErr != nil {
		return f.health, f.healthErr
	}
	return &provider.HealthCheckResult{Healthy: true, Message: "endpoint healthy"}, nil
}

func (f *fakeMythicStatusProbe) Disconnect(context.Context) error { return nil }

func TestAssessMythicStatusComposeFailureStillChecksEndpoint(t *testing.T) {
	cfg := config.C2Config{HasuraSecret: "secret"}
	probe := &fakeMythicStatusProbe{lifecycleErr: errors.New("docker offline")}

	status, message := assessMythicStatus(cfg, false, probe, time.Second, time.Second)
	if status != "Running" || probe.connectCalls != 1 {
		t.Fatalf("endpoint-only status = %q, connects %d; message %q", status, probe.connectCalls, message)
	}
	if !strings.Contains(message, "compose status unknown: docker offline") || !strings.Contains(message, "endpoint healthy") {
		t.Fatalf("message = %q", message)
	}

	probe = &fakeMythicStatusProbe{lifecycleErr: errors.New("docker offline")}
	status, message = assessMythicStatus(cfg, true, probe, time.Second, time.Second)
	if status != "Unknown" || probe.connectCalls != 1 {
		t.Fatalf("explicit-name status = %q, connects %d; message %q", status, probe.connectCalls, message)
	}
}

func TestAssessMythicStatusMissingExplicitProjectIsNotDeployed(t *testing.T) {
	cfg := config.C2Config{HasuraSecret: "secret"}
	missing := &mythic.LifecycleStatus{State: mythic.LifecycleNotDeployed}

	probe := &fakeMythicStatusProbe{lifecycle: missing}
	status, message := assessMythicStatus(cfg, true, probe, time.Second, time.Second)
	if status != "Not deployed" || probe.connectCalls != 1 {
		t.Fatalf("explicit missing status = %q, connects %d", status, probe.connectCalls)
	}
	if !strings.Contains(message, "no local Compose project") || !strings.Contains(message, "endpoint healthy") {
		t.Fatalf("message = %q", message)
	}

	probe = &fakeMythicStatusProbe{lifecycle: missing}
	status, _ = assessMythicStatus(cfg, false, probe, time.Second, time.Second)
	if status != "Running" {
		t.Fatalf("endpoint-only missing-project status = %q, want Running", status)
	}
}

func TestAssessMythicStatusWithoutSecretDoesNotProbeEndpoint(t *testing.T) {
	probe := &fakeMythicStatusProbe{lifecycleErr: errors.New("docker offline")}
	status, message := assessMythicStatus(config.C2Config{}, false, probe, time.Second, time.Second)
	if status != "Unknown" || probe.connectCalls != 0 {
		t.Fatalf("status/connects = %q/%d", status, probe.connectCalls)
	}
	if !strings.Contains(message, "hasura_secret not configured") {
		t.Fatalf("message = %q", message)
	}
}

func TestAssessMythicStatusTerminalComposeStateSkipsEndpoint(t *testing.T) {
	probe := &fakeMythicStatusProbe{lifecycle: &mythic.LifecycleStatus{State: mythic.LifecycleStopped, Containers: 2}}
	status, _ := assessMythicStatus(config.C2Config{HasuraSecret: "secret"}, false, probe, time.Second, time.Second)
	if status != "Stopped" || probe.connectCalls != 0 {
		t.Fatalf("status/connects = %q/%d", status, probe.connectCalls)
	}
}

func TestAssessMythicStatusAPIProbeGetsFreshTimeout(t *testing.T) {
	probe := &fakeMythicStatusProbe{
		lifecycleFunc: func(ctx context.Context) (*mythic.LifecycleStatus, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	apiBudget := make(chan time.Duration, 1)
	probe.connectFunc = func(ctx context.Context) error {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Error("API probe context has no deadline")
			return nil
		}
		apiBudget <- time.Until(deadline)
		return nil
	}

	status, _ := assessMythicStatus(config.C2Config{HasuraSecret: "secret"}, false, probe, 10*time.Millisecond, 200*time.Millisecond)
	if status != "Running" {
		t.Fatalf("status = %q, want endpoint-only Running", status)
	}
	if remaining := <-apiBudget; remaining < 50*time.Millisecond {
		t.Fatalf("API probe inherited exhausted lifecycle budget; remaining %s", remaining)
	}
}

func TestRunHealthChecksConcurrentAndOrdered(t *testing.T) {
	started := make(chan string, 2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })

	checks := []func() healthStatus{
		func() healthStatus {
			started <- "first"
			<-release
			return healthStatus{name: "first"}
		},
		func() healthStatus {
			started <- "second"
			return healthStatus{name: "second"}
		},
	}

	resultCh := make(chan []healthStatus, 1)
	go func() { resultCh <- runHealthChecks(checks) }()

	seen := map[string]bool{}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for len(seen) < 2 {
		select {
		case name := <-started:
			seen[name] = true
		case <-timer.C:
			t.Fatalf("health checks did not start concurrently; saw %v", seen)
		}
	}
	releaseOnce.Do(func() { close(release) })

	select {
	case rows := <-resultCh:
		if len(rows) != 2 || rows[0].name != "first" || rows[1].name != "second" {
			t.Fatalf("rows = %+v, want configured order first,second", rows)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("health checks did not finish")
	}
}

func TestLoadExecProvidersReturnsValidConfigsAlongsideInvalidOnes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	providersDir := filepath.Join(home, ".c4", "providers")
	if err := os.MkdirAll(providersDir, 0o700); err != nil {
		t.Fatal(err)
	}
	valid := []byte("type: exec\nname: worker\nstart: /bin/true\n")
	if err := os.WriteFile(filepath.Join(providersDir, "worker.yaml"), valid, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(providersDir, "broken.yaml"), []byte("type: invalid\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	providers, err := loadExecProviders()
	if err == nil {
		t.Fatal("invalid provider YAML must still be reported")
	}
	if len(providers) != 1 || providers[0].Name() != "worker" {
		t.Fatalf("valid provider was discarded with the invalid one: %#v", providers)
	}
}

func TestLoadExecProvidersTightensExistingDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	providersDir := filepath.Join(home, ".c4", "providers")
	if err := os.MkdirAll(providersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(providersDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := loadExecProviders(); err != nil {
		t.Fatalf("loadExecProviders: %v", err)
	}
	info, err := os.Stat(providersDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Fatalf("providers dir mode = %o, want 700", got)
	}
}
