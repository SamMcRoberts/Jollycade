package main

import (
	"net/http/httptest"
	"testing"
	"time"
)

// A listener that stops reading is closed once its buffer is full, instead of
// silently missing events; listeners that keep up still get everything.
func TestEmitClosesSlowListener(t *testing.T) {
	a := &App{subs: map[chan string]bool{}}
	slow := make(chan string, 2) // never read until the end
	fast := make(chan string, 64)
	a.subs[slow] = true
	a.subs[fast] = true

	for i := 0; i < 5; i++ {
		a.emit("scan", map[string]any{"n": i})
	}

	a.subsMu.Lock()
	_, stillSlow := a.subs[slow]
	_, stillFast := a.subs[fast]
	a.subsMu.Unlock()
	if stillSlow {
		t.Error("the slow listener is still subscribed")
	}
	if !stillFast {
		t.Error("the listener that keeps up was dropped")
	}
	if len(fast) != 5 {
		t.Errorf("the listener that keeps up got %d of 5 events", len(fast))
	}
	got := 0
	for range slow { // ends only if emit closed it
		got++
	}
	if got != 2 {
		t.Errorf("the slow listener got %d buffered events before closing, want 2", got)
	}
}

// hEvents ends the response once emit has dropped its listener, so the page's
// EventSource reconnects.
func TestEventsStreamEndsWhenDropped(t *testing.T) {
	a := &App{subs: map[chan string]bool{}}
	done := make(chan struct{})
	go func() {
		a.hEvents(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/events", nil))
		close(done)
	}()

	var ch chan string
	for deadline := time.Now().Add(2 * time.Second); ch == nil; {
		if time.Now().After(deadline) {
			t.Fatal("hEvents never subscribed")
		}
		a.subsMu.Lock()
		for c := range a.subs {
			ch = c
		}
		a.subsMu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	a.subsMu.Lock()
	delete(a.subs, ch)
	close(ch)
	a.subsMu.Unlock()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("hEvents kept running after its listener was closed")
	}
}
