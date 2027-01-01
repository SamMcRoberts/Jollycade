package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArtFolder(t *testing.T) {
	noPolycadeList(t)
	base := t.TempDir()
	roms, art := filepath.Join(base, "roms"), filepath.Join(base, "art")
	writeTree(t, roms, map[string]string{
		"nes/Contra (USA).nes":           "rom",
		"nes/images/Contra (USA).png":    "png",
		"nes/videos/Contra (USA).mp4":    "mp4",
		"nes/Metroid (USA).nes":          "rom",
		"nes/images/Metroid (USA).png":   "png",
		"n64/USA/Tetris (USA).z64":       "rom",
		"arcade/dkong.zip":               "rom",
		"arcade/galaga.zip":              "rom",
		"arcade/marquee/galaga.png":      "png",
		"arcade/images/galaga-image.png": "png",
	})
	writeTree(t, art, map[string]string{
		"nes/images/contra (usa).JPG":         "jpg",
		"nes/videos/Contra (USA).webm":        "webm",
		"nes/marquees/Contra (USA).png":       "png",
		"extra/nes/marquees/Contra (USA).png": "png",
		"USA/images/Tetris (USA).png":         "png",
		"arcade/marquees/dkong.gif":           "gif",
		"extra/arcade/bezels/dkong.zip":       "zip",
	})
	a := &App{dir: t.TempDir()}
	scan := func() map[string]*Game {
		t.Helper()
		games, _ := a.scanRoots([]string{roms}, nil)
		m := map[string]*Game{}
		for _, g := range games {
			m[stem(g.Path)] = g
		}
		if len(m) != 5 {
			t.Fatalf("games: %d", len(m))
		}
		return m
	}
	in := func(root string, p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got %q, want %q", what, got, want)
		}
	}

	m := scan()
	plain := libraryDump([]*Game{m["Contra (USA)"], m["Metroid (USA)"], m["Tetris (USA)"], m["dkong"], m["galaga"]})
	check("off by default", m["Contra (USA)"].Image, in(roms, "nes/images/Contra (USA).png"))
	check("no bezel", a.mameBezelDir(m["dkong"]), "")

	a.cfg.ArtFolder = art // the ROM folders did not change: setting the folder alone must be enough
	m = scan()
	c := m["Contra (USA)"]
	check("image", c.Image, in(art, "nes/images/contra (usa).JPG"))
	check("video", c.Video, in(art, "nes/videos/Contra (USA).webm"))
	check("extra comes first", c.Marquee, in(art, "extra/nes/marquees/Contra (USA).png"))
	check("a game with no art of its own", m["Metroid (USA)"].Image, in(roms, "nes/images/Metroid (USA).png"))
	check("ROM in a subfolder", m["Tetris (USA)"].Image, in(art, "USA/images/Tetris (USA).png"))
	check("a .gif is no still", m["dkong"].Marquee, "")
	check("moving marquee", a.marqueeMotion(m["dkong"]), in(art, "arcade/marquees/dkong.gif"))
	check("bezel", a.mameBezelDir(m["dkong"]), in(art, "extra/arcade/bezels"))

	// nothing changed: every folder is reused, art included
	m = scan()
	if a.scanReused != 3 {
		t.Errorf("reused %d folders, want 3", a.scanReused)
	}
	check("reused", m["Contra (USA)"].Marquee, in(art, "extra/nes/marquees/Contra (USA).png"))

	// art added in a folder that was not there before
	writeTree(t, art, map[string]string{"extra/arcade/marquees/galaga.png": "png"})
	m = scan()
	check("new art", m["galaga"].Marquee, in(art, "extra/arcade/marquees/galaga.png"))
	if a.scanReused != 2 {
		t.Errorf("reused %d folders after a change to one system's art, want 2", a.scanReused)
	}

	a.cfg.ArtFolder = ""
	m = scan()
	if got := libraryDump([]*Game{m["Contra (USA)"], m["Metroid (USA)"], m["Tetris (USA)"], m["dkong"], m["galaga"]}); got != plain {
		t.Errorf("turned off again:\n%s\nwant:\n%s", got, plain)
	}
}

func TestArtFolderSteam(t *testing.T) {
	art := t.TempDir()
	writeTree(t, art, map[string]string{"extra/steam/marquees/220.png": "png", "extra/steam/marquees/220.mp4": "mp4"})
	g := pcGame("steam", "220", "Half-Life 2", "steam://rungameid/220", "x")
	g.Marquee, g.Image = "logo.png", "header.jpg"
	applyArt(g, func(g *Game, kind string, exts ...string) string { return artFile(art, g, kind, exts...) })
	if g.Marquee != filepath.Join(art, "extra", "steam", "marquees", "220.png") || g.Image != "header.jpg" {
		t.Fatalf("steam art: %q %q", g.Marquee, g.Image)
	}
	a := &App{}
	a.cfg.ArtFolder = art
	if p := a.marqueeMotion(g); filepath.Base(p) != "220.mp4" {
		t.Fatalf("steam moving marquee: %q", p)
	}
	if p := artFile(art, pcGame("gog", "7", "Gog Game", `C:\Games\steam\marquees\220.exe`), "marquees", ".png"); p != "" {
		t.Fatalf("a GOG game has no place in the art folder: %q", p)
	}
}

func TestArtFolderSetting(t *testing.T) {
	noPolycadeList(t)
	a := &App{dir: t.TempDir(), byID: map[string]*Game{}, subs: map[chan string]bool{}}
	a.cfg.NoPC = true
	mux := http.NewServeMux()
	a.routes(mux, "/t")
	set := func(dir string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/t/api/artfolder?set="+url.QueryEscape(dir), nil))
		if !strings.Contains(w.Body.String(), `"ok":true`) {
			t.Fatalf("set %q: %s", dir, w.Body)
		}
		if a.artFolder() != dir {
			t.Fatalf("art folder is %q, want %q", a.artFolder(), dir)
		}
		b, _ := os.ReadFile(a.p("config.json"))
		if strings.Contains(string(b), "artFolder") != (dir != "") {
			t.Fatalf("config.json after %q: %s", dir, b)
		}
		for i := 0; i < 200; i++ { // let the scan it starts finish before the folder is removed
			time.Sleep(10 * time.Millisecond)
			a.mu.RLock()
			busy := a.scanning
			a.mu.RUnlock()
			if !busy && exists(a.p("data", "library.gob")) {
				break
			}
		}
	}
	os.MkdirAll(a.p("data"), 0o755)
	set(filepath.Join(a.dir, "my art"))
	set("")
	a.st.Lock = "UUDD"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/t/api/artfolder?set=x", nil))
	if a.artFolder() != "" || !strings.Contains(w.Body.String(), "locked") {
		t.Fatalf("changed while locked: %s", w.Body)
	}
}
