package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var png1 = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")

func fakePolycade(t *testing.T) *httptest.Server {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v2/playlist"):
			fmt.Fprintf(w, `{"success":true,"data":{"count":3,"rows":[
			 {"id":26,"title":"Pixelart - Lake","content":[{"playlistIndex":0,"url":"%[1]s/m/a.png?sig=1","mediaItem":{"id":1,"mediaType":{"id":4,"mediaCategory":{"id":2,"name":"Image"}}}}]},
			 {"id":68,"title":"Commercials","content":[{"playlistIndex":1,"url":"%[1]s/m/c.png","mediaItem":{"mediaType":{"mediaCategory":{"name":"Image"}}}},{"playlistIndex":0,"url":"%[1]s/m/b.png","mediaItem":{"mediaType":{"mediaCategory":{"name":"Image"}}}}]},
			 {"id":70,"title":"Broken","content":[{"playlistIndex":0,"url":"javascript:alert(1)"}]}]}}`, srv.URL)
		case strings.HasPrefix(r.URL.Path, "/m/"):
			w.Write(append(append([]byte{}, png1...), make([]byte, 4096)...))
		default:
			http.NotFound(w, r)
		}
	}))
	return srv
}

func TestScreensaverGallery(t *testing.T) {
	srv := fakePolycade(t)
	defer srv.Close()
	// Keep a real Polycade install's media out of the test.
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	catList, catErr = map[string][]playlist{}, map[string]error{}
	a := &App{dir: t.TempDir(), subs: map[chan string]bool{}}
	a.cfg.PolycadeAPI = srv.URL + "/api/v2"
	os.MkdirAll(a.p("data"), 0o755)
	cat, err := a.catalog()
	if err != nil || len(cat) != 2 {
		t.Fatalf("catalog: %v %+v", err, cat)
	}
	if cat[0].Title != "Commercials" || len(cat[0].Items) != 2 || !strings.HasSuffix(cat[0].Items[0].URL, "b.png") {
		t.Fatalf("order wrong: %+v", cat[0])
	}
	if f, src := a.saverFiles(); len(f) != 0 || src != "games" {
		t.Fatalf("empty store should fall back to games, got %v %s", f, src)
	}
	if err := a.fetchSaver(cat[0]); err != nil {
		t.Fatal(err)
	}
	if exists(a.saverDir(68) + ".part") {
		t.Fatal("part folder left behind")
	}
	a.st.SaverMode, a.st.SaverID = "polycade", 68
	if f, src := a.saverFiles(); len(f) != 2 || src != "gallery" {
		t.Fatalf("picked saver not used: %v %s", f, src)
	}
	if err := a.fetchSaver(cat[0]); err != nil { // second time: nothing to do
		t.Fatal(err)
	}
	a.st.SaverID = 26 // picked but never downloaded: falls back without failing
	if _, src := a.saverFiles(); src != "games" {
		t.Fatalf("missing pick should fall back, got %s", src)
	}
	os.WriteFile(a.p("screensaver", "mine.png"), png1, 0o644)
	a.st.SaverMode = "games"
	if _, src := a.saverFiles(); src != "games" {
		t.Fatal("games mode must ignore own files")
	}
	// first run: everything missing comes down, both kinds, and it is remembered
	a.prefetchSets(false)
	if !a.st.Fetched || len(mediaIn(a.saverDir(26))) != 1 || len(mediaIn(a.marqDir(26))) != 1 || len(mediaIn(a.marqDir(68))) != 2 {
		t.Fatalf("prefetch: fetched=%v", a.st.Fetched)
	}
	// marquee decal sets: same server, their own folder, shown only while no game is up
	mq, err := a.marquees()
	if err != nil || len(mq) != 2 {
		t.Fatalf("marquees: %v %d", err, len(mq))
	}
	if err := a.fetchSet(mq[0], a.marqDir(mq[0].ID), "saverpick"); err != nil {
		t.Fatal(err)
	}
	if len(mediaIn(a.marqDir(68))) != 2 || len(mediaIn(a.saverDir(68))) != 2 {
		t.Fatal("marquee sets and screensavers must not share a folder")
	}
	a.byID = map[string]*Game{"g": {ID: "g", Title: "G", Marquee: "m.png"}}
	if st := a.marqueeState(""); len(st["set"].([]any)) != 0 {
		t.Fatal("no decal set chosen yet")
	}
	a.st.MarqID = 68
	if st := a.marqueeState(""); len(st["set"].([]any)) != 2 || st["id"] != "" {
		t.Fatalf("idle marquee should carry the decal set: %v", st)
	}
	if st := a.marqueeState("g"); st["id"] != "g" || st["art"] != true {
		t.Fatalf("a game on screen wins over the decal set: %v", st)
	}
	a.st.NoMarq = true
	if st := a.marqueeState("g"); st["id"] != "" || st["off"] != true {
		t.Fatalf("marquee turned off: %v", st)
	}
	a.st.NoMarq = false
	a.st.SaverMode, a.st.Attract = "folder", true
	if f, src := a.saverFiles(); len(f) != 0 || src != "attract" {
		t.Fatal("attract mode, when on, plays in place of the chosen screensaver")
	}
	a.st.Attract = false
	if _, src := a.saverFiles(); src != "folder" {
		t.Fatal("turning attract mode off must bring the chosen screensaver back")
	}
	a.games = nil
	for i := 0; i < 90; i++ {
		g := &Game{ID: fmt.Sprint("g", i), Sys: "nes", Title: fmt.Sprint("Game ", i), PrimAll: i%10 != 0, Hidden: i == 5}
		if i < 20 {
			g.Image = "x.png"
		}
		a.games = append(a.games, g)
	}
	run := a.attractRun(30)
	withArt, seen := 0, map[string]bool{}
	for _, it := range run {
		id := it["id"].(string)
		if seen[id] || id == "g5" || id == "g0" || id == "g10" {
			t.Fatalf("bad pick %s", id)
		}
		seen[id] = true
		if it["image"].(bool) {
			withArt++
		}
	}
	if len(run) != 30 || withArt != 17 { // 20 with art, minus g0, g10 (not primary) and g5 (hidden)
		t.Fatalf("attract run: %d games, %d with art", len(run), withArt)
	}
	a.st.SaverMode = "folder"
	if f, src := a.saverFiles(); len(f) != 1 || src != "folder" {
		t.Fatalf("own files: %v %s", f, src)
	}
}

func TestResetMovesNotDeletes(t *testing.T) {
	a := &App{dir: t.TempDir(), subs: map[chan string]bool{}}
	ra, poly := a.p("emulators", "ra"), a.p("polycade")
	a.cfg.RetroArchDir, a.cfg.MameDir, a.cfg.ImportFrom = ra, a.p("emulators", "mame"), poly
	w := func(p, s string) { os.MkdirAll(filepath.Dir(p), 0o755); os.WriteFile(p, []byte(s), 0o644) }
	w(filepath.Join(ra, "config", "remaps", "Snes9x", "Pinball.rmp"), "mine")
	w(filepath.Join(ra, "retroarch.cfg"), "mine")
	w(filepath.Join(poly, "retroarch", "config", "remaps", "Nestopia", "Nestopia.rmp"), "polycade")
	w(a.p("saves", "states", "nes", "x.slot1.state"), "save")
	msg, err := a.resetThing("maps")
	if err != nil || !strings.Contains(msg, "back to Polycade") {
		t.Fatalf("%q %v", msg, err)
	}
	if exists(filepath.Join(ra, "config", "remaps", "Snes9x", "Pinball.rmp")) || !exists(filepath.Join(ra, "config", "remaps", "Nestopia", "Nestopia.rmp")) {
		t.Fatal("maps not swapped")
	}
	found, _ := filepath.Glob(a.p("backup", "controller-maps-*", "config", "remaps", "Snes9x", "Pinball.rmp"))
	if len(found) != 1 {
		t.Fatal("old map was not kept in backup")
	}
	if b, _ := os.ReadFile(filepath.Join(ra, "retroarch.cfg")); string(b) != "mine" {
		t.Fatal("maps reset touched retroarch.cfg")
	}
	if msg, err = a.resetThing("states"); err != nil {
		t.Fatal(err)
	}
	found, _ = filepath.Glob(a.p("backup", "save-states-*", "states", "nes", "x.slot1.state"))
	if len(found) != 1 || exists(a.p("saves", "states")) {
		t.Fatalf("states: %q %v", msg, found)
	}
	if msg, _ = a.resetThing("states"); !strings.Contains(msg, "no save states") {
		t.Fatalf("second reset: %q", msg)
	}
	if msg, err = a.resetThing("retroarch"); err != nil || exists(filepath.Join(ra, "retroarch.cfg")) {
		t.Fatalf("retroarch: %q %v", msg, err)
	}
	a.sess = &Session{}
	if _, err = a.resetThing("mame"); err == nil {
		t.Fatal("reset must refuse while a game runs")
	}
}

// With Polycade's server down, one failed request answers everyone for a minute;
// after that it is tried again, and a good answer clears the failure.
func TestCatalogFailureIsRemembered(t *testing.T) {
	var hits atomic.Int32
	var down atomic.Bool
	down.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if down.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{"success":true,"data":{"count":0,"rows":[]}}`))
	}))
	defer srv.Close()
	catMu.Lock()
	catList, catErr, catErrAt = map[string][]playlist{}, map[string]error{}, map[string]time.Time{}
	catMu.Unlock()
	a := &App{dir: t.TempDir()}
	a.cfg.PolycadeAPI = srv.URL
	for i := 0; i < 5; i++ {
		if _, err := a.catalog(); err == nil {
			t.Fatal("a failing server gave no error")
		}
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("the server was asked %d times within the minute, want 1", n)
	}
	if _, err := a.marquees(); err == nil || hits.Load() != 2 {
		t.Fatalf("the marquee list is remembered apart from the screensaver list: %v, %d requests", err, hits.Load())
	}
	catMu.Lock()
	catErrAt["Standard"] = time.Now().Add(-2 * time.Minute) // the minute is up
	catMu.Unlock()
	down.Store(false)
	if _, err := a.catalog(); err != nil || hits.Load() != 3 {
		t.Fatalf("after the minute it should be tried again and work: %v, %d requests", err, hits.Load())
	}
	catMu.Lock()
	left := catErr["Standard"]
	catMu.Unlock()
	if left != nil {
		t.Fatalf("a good answer should clear the remembered failure: %v", left)
	}
}
