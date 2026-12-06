package cmd

import (
	"testing"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
	"github.com/CR1MS0N-Operator/c4/pkg/mythic"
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
