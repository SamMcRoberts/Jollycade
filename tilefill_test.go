package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestTileFillPref(t *testing.T) {
	a := v2App(t)
	mux := http.NewServeMux()
	a.routes(mux, "/t")
	srv := httptest.NewServer(mux)
	defer srv.Close()
	fill := func() bool { return a.boot()["state"].(map[string]any)["tileFill"].(bool) }
	set := func(q string) {
		r, err := http.Post(srv.URL+"/t/api/pref?"+q, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
	}
	saved := func() bool {
		b, _ := os.ReadFile(a.p("data", "state.json"))
		return strings.Contains(string(b), `"tileFill":true`)
	}

	if fill() {
		t.Fatal("whole pictures are the default")
	}
	set("tileFill=1")
	if !fill() || !saved() {
		t.Fatal("turning it on is reported to the menu and saved")
	}
	set("sounds=1")
	if !fill() {
		t.Fatal("another setting leaves it alone")
	}
	set("tileFill=0")
	if fill() || saved() {
		t.Fatal("turning it off is reported to the menu and saved")
	}
}
