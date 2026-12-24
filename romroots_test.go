package main

import (
	"encoding/json"
	"testing"
)

// Before a ROM folder is chosen, the page still gets an empty list: first-run
// setup and Settings read romRoots[0] and romRoots.length, which fail on null.
func TestRomRootsEmptyIsAList(t *testing.T) {
	a := &App{}
	b, err := json.Marshal(map[string]any{"romRoots": a.romRoots()})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"romRoots":[]}` {
		t.Fatalf("got %s", b)
	}
}
