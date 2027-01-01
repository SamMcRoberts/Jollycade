package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// kindApp: an App in an empty folder on a PC with no trace of Polycade.
func kindApp(t *testing.T) *App {
	t.Helper()
	base := t.TempDir()
	t.Setenv("APPDATA", filepath.Join(base, "appdata"))
	t.Setenv("AppData", filepath.Join(base, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "appdata"))
	t.Setenv("HOME", filepath.Join(base, "home"))
	a := &App{dir: filepath.Join(base, "Jollycade"), subs: map[chan string]bool{}, byID: map[string]*Game{}}
	a.st.Plays, a.st.Fav = map[string]*PlayStat{}, map[string]bool{}
	os.MkdirAll(a.p("data"), 0o755)
	return a
}

// The kind of cabinet is decided once, by whether Polycade's software is on the PC, and kept:
// a PC that gets a Polycade folder later stays a PC, and config.json can overrule both.
func TestCabinetKind(t *testing.T) {
	a := kindApp(t)
	if a.polycade() {
		t.Fatal("a PC with no Polycade folder was set up as a Polycade")
	}
	if a.st.Cabinet != "pc" {
		t.Fatalf("the choice was not kept: %q", a.st.Cabinet)
	}
	if b, _ := os.ReadFile(a.p("data", "state.json")); !strings.Contains(string(b), `"cabinet": "pc"`) && !strings.Contains(string(b), `"cabinet":"pc"`) {
		t.Fatalf("the choice was not saved: %s", b)
	}

	// Polycade's settings folder is there on first run: a Polycade
	b := kindApp(t)
	os.MkdirAll(polycadeData(), 0o755)
	if !b.polycade() || b.st.Cabinet != "polycade" {
		t.Fatalf("Polycade's folder was there and the cabinet is %q", b.st.Cabinet)
	}

	// decided already: what is on the disk now changes nothing
	c := kindApp(t)
	c.st.Cabinet = "pc"
	os.MkdirAll(polycadeData(), 0o755)
	if c.polycade() {
		t.Fatal("a cabinet set up as a PC turned into a Polycade")
	}
	d := kindApp(t)
	d.st.Cabinet = "polycade"
	if !d.polycade() {
		t.Fatal("a cabinet set up as a Polycade turned into a PC when its folder went")
	}

	// config.json has the last word, and leaves what was decided alone
	e := kindApp(t)
	e.st.Cabinet, e.cfg.Cabinet = "polycade", "pc"
	if e.polycade() || e.st.Cabinet != "polycade" {
		t.Fatalf("config did not overrule: %v %q", e.polycade(), e.st.Cabinet)
	}
	f := kindApp(t)
	f.cfg.Cabinet = "polycade"
	if !f.polycade() {
		t.Fatal(`"cabinet": "polycade" in config.json was ignored`)
	}
}

// A PC asks nothing of Polycade's server, shows none of Polycade's gallery, and plays
// Jollycade's own screensavers, all five in turn or the one that was picked.
func TestPCScreensavers(t *testing.T) {
	var hits atomic.Int32
	poly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); http.NotFound(w, r) }))
	defer poly.Close()
	catMu.Lock()
	catList, catErr = map[string][]playlist{}, map[string]error{}
	catMu.Unlock()
	a := kindApp(t)
	a.cfg.PolycadeAPI, a.cfg.Cabinet = poly.URL+"/api/v2", "pc" // even told where Polycade's server is
	mux := http.NewServeMux()
	a.routes(mux, "/t")
	srv := httptest.NewServer(mux)
	defer srv.Close()
	request := func(method, path string, into any) int {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+"/t/api/"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if into != nil && res.StatusCode == 200 {
			if err := json.NewDecoder(res.Body).Decode(into); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
		}
		return res.StatusCode
	}
	var boot struct{ Polycade bool }
	request("GET", "boot", &boot)
	if boot.Polycade {
		t.Fatal("boot says this PC is a Polycade")
	}
	var sv struct {
		Polycade    bool
		PolycadeNow bool
		Mode, Scene string
		Source      string
		List        []json.RawMessage
		Marquees    []json.RawMessage
		Scenes      []struct{ ID, Title, About string }
	}
	request("GET", "savers", &sv)
	if sv.Polycade || sv.PolycadeNow || len(sv.List) != 0 || len(sv.Marquees) != 0 {
		t.Fatalf("Polycade's gallery on a PC: %+v", sv)
	}
	if len(sv.Scenes) != len(saverScenes) || sv.Scenes[1].ID != "grid" || sv.Scenes[1].Title != "Neon Grid" {
		t.Fatalf("scenes: %+v", sv.Scenes)
	}
	type item struct{ Kind, Scene string }
	var s struct {
		Source string
		Items  []item
	}
	request("GET", "saver", &s) // nothing picked, no games: all of Jollycade's own
	if s.Source != "scenes" || len(s.Items) != len(saverScenes) {
		t.Fatalf("automatic on a PC: %+v", s)
	}
	seen := map[string]bool{}
	for _, it := range s.Items {
		if it.Kind != "scene" || !sceneKnown(it.Scene) || seen[it.Scene] {
			t.Fatalf("items: %+v", s.Items)
		}
		seen[it.Scene] = true
	}
	var ok struct{ OK bool }
	if request("POST", "saverpick?mode=scene&scene=nope", &ok); ok.OK {
		t.Fatal("a scene that does not exist was accepted")
	}
	if request("POST", "saverpick?mode=scene&scene=grid", &ok); !ok.OK {
		t.Fatal("picking Neon Grid was refused")
	}
	s.Items = nil
	request("GET", "saver", &s)
	if s.Source != "scenes" || len(s.Items) != 1 || s.Items[0] != (item{"scene", "grid"}) {
		t.Fatalf("after picking Neon Grid: %+v", s)
	}
	sv.Scenes = nil
	request("GET", "savers", &sv)
	if sv.Mode != "scene" || sv.Scene != "grid" {
		t.Fatalf("the pick was not kept: %q %q", sv.Mode, sv.Scene)
	}
	if hits.Load() != 0 {
		t.Fatalf("a PC asked Polycade's server %d times", hits.Load())
	}
}
