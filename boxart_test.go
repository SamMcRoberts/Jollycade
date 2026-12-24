package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCovers stands in for the thumbnail collection: name → how to answer. Anything else is 404.
type fakeCovers struct {
	mu    sync.Mutex
	serve map[string]func(w http.ResponseWriter)
	asked []string
}

func newFakeCovers(t *testing.T) *fakeCovers {
	t.Helper()
	f := &fakeCovers{serve: map[string]func(w http.ResponseWriter){}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, _ := url.PathUnescape(filepath.Base(r.URL.Path))
		name = strings.TrimSuffix(name, ".png")
		f.mu.Lock()
		f.asked = append(f.asked, name)
		h := f.serve[name]
		f.mu.Unlock()
		if !strings.Contains(r.URL.Path, "/Nintendo_-_Nintendo_Entertainment_System/master/Named_Boxarts/") || h == nil {
			http.NotFound(w, r)
			return
		}
		h(w)
	}))
	t.Cleanup(srv.Close)
	old := thumbBase
	thumbBase = srv.URL + "/"
	t.Cleanup(func() { thumbBase = old })
	return f
}

func (f *fakeCovers) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.asked
	f.asked = nil
	return a
}

func coverPNG(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "image/png")
	w.Write(append(append([]byte{}, png1...), make([]byte, 200)...))
}

func TestFetchArtTriesRegions(t *testing.T) {
	f := newFakeCovers(t)
	f.serve["Game (World)"] = coverPNG
	a := &App{dir: t.TempDir()}
	g := &Game{Sys: "nes", Path: filepath.Join(a.dir, "roms", "a", "Game.nes"), Title: "Game"}
	p := a.fetchArt(context.Background(), g)
	if p == "" {
		t.Fatal("no cover")
	}
	if got := strings.Join(f.take(), "|"); got != "Game|Game (USA)|Game (World)" {
		t.Fatalf("asked for %s", got)
	}
	if filepath.Base(p) != gameID(g.Path)+".png" {
		t.Fatalf("cover kept as %s, want it under the game's id", p)
	}
	// a second ROM with the same file name in another folder has its own cover
	g2 := &Game{Sys: "nes", Path: filepath.Join(a.dir, "roms", "b", "Game.nes"), Title: "Game"}
	if p2 := a.fetchArt(context.Background(), g2); p2 == "" || p2 == p {
		t.Fatalf("second game's cover %q, first %q", p2, p)
	}
	// a name with a region in it is asked for as it is
	f.take()
	g3 := &Game{Sys: "nes", Path: filepath.Join(a.dir, "roms", "Other (Japan).nes"), Title: "Other"}
	if a.fetchArt(context.Background(), g3) != "" {
		t.Fatal("cover for a game the server does not have")
	}
	if got := strings.Join(f.take(), "|"); got != "Other (Japan)" {
		t.Fatalf("asked for %s", got)
	}
}

func TestFetchArtMissingOnlyOn404(t *testing.T) {
	f := newFakeCovers(t)
	a := &App{dir: t.TempDir()}
	g := &Game{Sys: "nes", Path: filepath.Join(a.dir, "Game (USA).nes"), Title: "Game"}
	p, _ := a.artCache(g)

	// busy server, then an HTML page that says 200: nothing saved, nothing marked missing
	f.serve["Game (USA)"] = func(w http.ResponseWriter) { w.WriteHeader(http.StatusTooManyRequests) }
	if a.fetchArt(context.Background(), g) != "" || exists(p+".none") {
		t.Fatal("a 429 marked the cover missing")
	}
	f.serve["Game (USA)"] = func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html><body>" + strings.Repeat("rate limited ", 20) + "</body></html>"))
	}
	if a.fetchArt(context.Background(), g) != "" || exists(p) || exists(p+".none") {
		t.Fatal("an HTML page was kept as a cover or marked it missing")
	}
	f.serve["Game (USA)"] = func(w http.ResponseWriter) { // no content type, still not a picture
		w.Write([]byte(strings.Repeat("<!DOCTYPE html>", 20)))
	}
	if a.fetchArt(context.Background(), g) != "" || exists(p) {
		t.Fatal("an untyped HTML page was kept as a cover")
	}

	// a real 404 is remembered for a day
	delete(f.serve, "Game (USA)")
	f.take()
	if a.fetchArt(context.Background(), g) != "" || !exists(p+".none") {
		t.Fatal("a 404 did not mark the cover missing")
	}
	f.take()
	f.serve["Game (USA)"] = coverPNG
	if a.fetchArt(context.Background(), g) != "" || len(f.take()) != 0 {
		t.Fatal("asked again within a day of a 404")
	}
	old := time.Now().Add(-25 * time.Hour)
	os.Chtimes(p+".none", old, old)
	if a.fetchArt(context.Background(), g) != p || exists(p+".none") {
		t.Fatal("did not ask again a day after a 404")
	}
}
