package cmd

import (
	"sync"
	"testing"
	"time"
)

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
