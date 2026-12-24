package main

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestStartExclusiveRunsOneAtATime(t *testing.T) {
	a := &App{}
	release := make(chan struct{})
	started := make(chan struct{})
	var ran atomic.Int32
	if !a.startExclusive("job", func() { ran.Add(1); close(started); <-release }) {
		t.Fatal("the first job did not start")
	}
	<-started
	if a.startExclusive("job", func() { ran.Add(1) }) {
		t.Fatal("a second job with the same name was allowed")
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		a.jobsMu.Lock()
		busy := a.jobs["job"]
		a.jobsMu.Unlock()
		if !busy {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if ran.Load() != 1 {
		t.Fatalf("the rejected job ran anyway: %d", ran.Load())
	}
	if !a.startExclusive("job", func() {}) {
		t.Fatal("a finished job could not be started again")
	}
	if !a.startExclusive("other", func() {}) {
		t.Fatal("a different job was blocked")
	}
}
