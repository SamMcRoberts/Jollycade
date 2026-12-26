package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pngOf(w, h int, c color.Color) []byte {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	png.Encode(&b, m)
	return b.Bytes()
}

// fakeSGDB answers like SteamGridDB for two games: Windjammers (id 1) has a hero, a
// logo and a wide grid; Contra (id 2) only an upright cover.
func fakeSGDB(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	pic := func(name string, w, h int) map[string]any {
		return map[string]any{"url": srv.URL + "/pic/" + name, "width": w, "height": h, "mime": "image/png"}
	}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" && !strings.HasPrefix(r.URL.Path, "/pic/") {
			w.WriteHeader(401)
			return
		}
		out := func(v any) { json.NewEncoder(w).Encode(map[string]any{"success": true, "data": v}) }
		switch p := r.URL.Path; {
		case strings.HasPrefix(p, "/search/autocomplete/"):
			switch strings.TrimPrefix(p, "/search/autocomplete/") {
			case "Windjammers":
				out([]any{map[string]any{"id": 9, "name": "Windjammers 2"}, map[string]any{"id": 1, "name": "Windjammers"}})
			case "Contra":
				out([]any{map[string]any{"id": 2, "name": "Contra"}})
			case "Nonesuch":
				out([]any{map[string]any{"id": 7, "name": "Something Else Entirely"}})
			case "Hydra":
				out([]any{map[string]any{"id": 41, "name": "Hydra", "types": []string{"steam"}}, map[string]any{"id": 40, "name": "Hydra", "release_date": 644198400}})
			case "The Last Blade":
				out([]any{map[string]any{"id": 50, "name": "The Last Blade", "types": []string{"steam", "gog"}, "release_date": 1472646519}, map[string]any{"id": 51, "name": "The Last Blade 2"}})
			case "Red Baron":
				out([]any{map[string]any{"id": 8, "name": "Red Baron Pack"}})
			case "Paperboy":
				out([]any{map[string]any{"id": 31, "name": "Paperboy", "release_date": 941673600}, map[string]any{"id": 30, "name": "Paperboy", "release_date": 444441600}})
			default:
				out([]any{})
			}
		case p == "/heroes/game/1":
			out([]any{pic("hero-square", 1000, 1000), pic("hero", 1920, 620)})
		case p == "/logos/game/1":
			if !strings.Contains(r.URL.RawQuery, "mimes=image%2Fpng&") && !strings.HasSuffix(r.URL.RawQuery, "mimes=image%2Fpng") {
				w.WriteHeader(400) // as SteamGridDB does when asked for JPEG logos
				return
			}
			out([]any{pic("logo", 400, 200)})
		case p == "/grids/game/1":
			out([]any{pic("cover", 600, 900), pic("grid", 920, 430)})
		case p == "/grids/game/2":
			out([]any{pic("cover", 600, 900)})
		case strings.HasPrefix(p, "/heroes/") || strings.HasPrefix(p, "/logos/"):
			w.WriteHeader(404)
		case strings.HasPrefix(p, "/pic/"):
			w.Header().Set("Content-Type", "image/png")
			switch strings.TrimPrefix(p, "/pic/") {
			case "hero":
				w.Write(pngOf(1920, 620, color.NRGBA{200, 0, 0, 255}))
			case "hero-square":
				w.Write(pngOf(100, 100, color.NRGBA{0, 0, 200, 255}))
			case "logo":
				w.Write(pngOf(400, 200, color.NRGBA{255, 255, 255, 255}))
			case "grid":
				w.Write(pngOf(920, 430, color.NRGBA{0, 200, 0, 255}))
			case "cover":
				w.Write(pngOf(60, 90, color.NRGBA{0, 0, 0, 255}))
			}
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	oldBase, oldGap := sgdbBase, sgdbGap
	sgdbBase, sgdbGap = srv.URL+"/", 0
	t.Cleanup(func() { sgdbBase, sgdbGap = oldBase, oldGap })
	return srv
}

func TestSGDBFindGame(t *testing.T) {
	fakeSGDB(t)
	c := &sgdbClient{key: "good"}
	for _, tc := range []struct {
		title string
		year  int
		want  int
	}{
		{"Windjammers", 1994, 1},      // the exact name wins over the first result
		{"Contra - Hard Corps", 0, 2}, // nothing for the whole title: its first part
		{"Nonesuch", 0, 0},            // a result that is not the game is not taken
		{"Red Baron", 1980, 0},        // nor one whose name only starts the same
		{"Paperboy", 1985, 30},        // two of that name: the one from nearest the year
		{"Paperboy", 0, 31},           // no year to go by: the first
		{"Paperboy", 2010, 0},         // released years away from both: neither
		{"Hydra", 1989, 40},           // dated near the year beats undated
		{"The Last Blade  Bakumatsu Roman - Gekka no Kenshi", 1997, 50}, // a Steam re-release from years later is still the game
		{"Qwxzy", 0, 0},
	} {
		if got, err := c.findGame(tc.title, tc.year); err != nil || got != tc.want {
			t.Errorf("%s (%d): got %d %v, want %d", tc.title, tc.year, got, err, tc.want)
		}
	}
	if _, err := (&sgdbClient{key: "bad"}).findGame("Contra", 0); err != errSGDBKey {
		t.Errorf("a refused key: %v", err)
	}
}

func TestFindArtFor(t *testing.T) {
	fakeSGDB(t)
	a := &App{dir: t.TempDir()}
	c := &sgdbClient{key: "good"}
	wj := &Game{Sys: "mame", Path: filepath.Join("C:", "games", "arcade", "wjammers.zip"), Title: "Windjammers"}
	m, i, err := a.findArtFor(c, wj, true, true)
	if err != nil || !m || !i {
		t.Fatalf("Windjammers: marquee %v image %v err %v", m, i, err)
	}
	f, err := os.Open(filepath.Join(a.foundRoot(), "arcade", "marquees", "wjammers.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	mq, _, err := image.Decode(f)
	f.Close()
	if err != nil || mq.Bounds().Dx() != marqueeW || mq.Bounds().Dy() != marqueeH {
		t.Fatalf("the marquee is %v (%v), want %dx%d", mq.Bounds(), err, marqueeW, marqueeH)
	}
	// the wide hero fills the marquee (red at the edge), the logo sits in the middle (white)
	if r, g, b, _ := mq.At(5, 180).RGBA(); r>>8 < 150 || g>>8 > 60 || b>>8 > 60 {
		t.Errorf("edge of the marquee is %d,%d,%d, want the hero's red", r>>8, g>>8, b>>8)
	}
	if r, g, b, _ := mq.At(960, 180).RGBA(); r>>8 < 200 || g>>8 < 200 || b>>8 < 200 {
		t.Errorf("middle of the marquee is %d,%d,%d, want the logo's white", r>>8, g>>8, b>>8)
	}
	if _, err := os.Stat(filepath.Join(a.foundRoot(), "arcade", "images", "wjammers.png")); err != nil {
		t.Errorf("the wide grid picture: %v", err)
	}

	// asked again, nothing is fetched: it is there
	if m, i, _ := a.findArtFor(&sgdbClient{key: "bad"}, wj, true, true); m || i {
		t.Error("art already found is not looked up again")
	}

	// Contra has only an upright cover and no hero or logo: both are marked missed
	ct := &Game{Sys: "nes", Path: filepath.Join("C:", "games", "nes", "Contra (U).zip"), Title: "Contra"}
	if m, i, err := a.findArtFor(c, ct, true, true); m || i || err != nil {
		t.Fatalf("Contra: marquee %v image %v err %v", m, i, err)
	}
	for _, p := range []string{filepath.Join("nes", "marquees", "Contra (U).jpg.none"), filepath.Join("nes", "images", "Contra (U).none")} {
		if _, err := os.Stat(filepath.Join(a.foundRoot(), p)); err != nil {
			t.Errorf("missed marker %s: %v", p, err)
		}
	}
	if m, i, err := a.findArtFor(&sgdbClient{key: "bad"}, ct, true, true); m || i || err != nil {
		t.Errorf("a recent miss is not asked about again: %v %v %v", m, i, err)
	}
	old := time.Now().Add(-foundMissFor - time.Hour)
	os.Chtimes(filepath.Join(a.foundRoot(), "nes", "images", "Contra (U).none"), old, old)
	if _, _, err := a.findArtFor(&sgdbClient{key: "bad"}, ct, false, true); err != errSGDBKey {
		t.Errorf("an old miss is asked about again: %v", err)
	}
}

func TestBuildMarqueeLogoOnly(t *testing.T) {
	logo := image.NewNRGBA(image.Rect(0, 0, 400, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 400; x++ {
			logo.Set(x, y, color.NRGBA{255, 255, 0, 255})
		}
	}
	m := buildMarquee(nil, logo)
	if m.Bounds().Dx() != marqueeW || m.Bounds().Dy() != marqueeH {
		t.Fatalf("size %v", m.Bounds())
	}
	if c := m.RGBAAt(960, 180); c.R < 250 || c.G < 250 || c.B > 5 {
		t.Errorf("a square logo sits in the middle, unstretched: %v", c)
	}
	if c := m.RGBAAt(100, 180); c.R != 0 || c.G != 0 || c.B != 0 {
		t.Errorf("on black either side: %v", c)
	}
	if u := usableWidth(m); u < 0.15 || u > 0.25 {
		t.Errorf("usable width of a 320-wide logo on 1920: %.2f", u)
	}
}

// Found art fills gaps only: a real marquee or picture always wins, but a found
// marquee beats the logo or tile picture standing in for one.
func TestScanUsesFoundArtInGaps(t *testing.T) {
	roms, _ := fakePolycadeList(t)
	a := &App{dir: t.TempDir()}
	put := func(rel string) string {
		p := filepath.Join(a.foundRoot(), rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
		return p
	}
	put(filepath.Join("arcade", "marquees", "1943.jpg"))
	put(filepath.Join("arcade", "images", "1943.png"))
	metroid := put(filepath.Join("nes", "marquees", "Metroid (U).jpg"))
	contraM := put(filepath.Join("nes", "marquees", "Contra (U).jpg"))
	contraI := put(filepath.Join("nes", "images", "Contra (U).png"))

	games, _ := a.scanRoots([]string{roms}, nil)
	got := map[string]*Game{}
	for _, g := range games {
		got[filepath.Base(g.Path)] = g
	}
	if g := got["1943.zip"]; filepath.Base(g.Marquee) != "marquee-1.jpeg" || filepath.Base(g.Image) != "header-1.jpg" {
		t.Errorf("Polycade's own art wins: %q %q", g.Marquee, g.Image)
	}
	if g := got["Metroid (U).zip"]; g.Marquee != metroid {
		t.Errorf("a found marquee beats the logo standing in for one: %q", g.Marquee)
	}
	if g := got["Contra (U).zip"]; g.Marquee != contraM || g.Image != contraI {
		t.Errorf("a game with no art takes what was found: %q %q", g.Marquee, g.Image)
	}
	if needsMarquee(got["Metroid (U).zip"]) || needsMarquee(got["1943.zip"]) {
		t.Error("games with a marquee are not looked up")
	}
	if g := got["ActRaiser (U) [!].zip"]; !needsMarquee(g) {
		t.Errorf("the tile picture standing in for a marquee still counts as missing: %q %q", g.Marquee, g.Image)
	}
	ar := *got["ActRaiser (U) [!].zip"]
	ar.Image = filepath.Join("C:", "art", "ActRaiser.png") // the Art Folder's own tile picture
	if !needsMarquee(&ar) {
		t.Errorf("Polycade's tile picture standing in still counts as missing when another picture replaced it: %q %q", ar.Marquee, ar.Image)
	}
}

// A picture SteamGridDB lists but cannot hand over is an error to retry, never a miss
// and never a marquee missing its hero.
func TestFindArtForDownloadFailures(t *testing.T) {
	srv := fakeSGDB(t)
	var lists http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
		pic := func(name string, wd, ht int) map[string]any {
			return map[string]any{"url": srv.URL + "/pic/" + name, "width": wd, "height": ht, "mime": "image/png"}
		}
		out := func(v any) { json.NewEncoder(w).Encode(map[string]any{"success": true, "data": v}) }
		switch r.URL.Path {
		case "/search/autocomplete/Broken":
			out([]any{map[string]any{"id": 3, "name": "Broken"}})
		case "/heroes/game/3":
			out([]any{pic("gone", 1920, 620)})
		case "/logos/game/3":
			out([]any{pic("logo", 400, 200)})
		case "/grids/game/3":
			out([]any{pic("gone", 920, 430)})
		default:
			w.WriteHeader(404)
		}
	}
	orig := srv.Config.Handler
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/pic/gone") {
			w.WriteHeader(500)
			return
		}
		if strings.Contains(r.URL.Path, "/3") || strings.HasSuffix(r.URL.Path, "/Broken") {
			lists(w, r)
			return
		}
		orig.ServeHTTP(w, r)
	})
	a := &App{dir: t.TempDir()}
	c := &sgdbClient{key: "good"}
	g := &Game{Sys: "nes", Path: filepath.Join("C:", "games", "nes", "Broken.zip"), Title: "Broken"}
	for _, want := range []struct{ m, i bool }{{true, false}, {false, true}} {
		m, i, err := a.findArtFor(c, g, want.m, want.i)
		if err == nil || m || i {
			t.Errorf("marquee %v picture %v: got %v %v, err %v; want an error", want.m, want.i, m, i, err)
		}
	}
	filepath.Walk(a.foundRoot(), func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			t.Errorf("nothing is saved or marked missed after a failed download: %s", p)
		}
		return nil
	})
}

// Download Box Art and Find Missing Art never fetch a picture for the same game.
func TestNeedsPictureLeavesCoversToBoxArt(t *testing.T) {
	a := &App{dir: t.TempDir()}
	snes := &Game{Sys: "snes", Path: filepath.Join("C:", "roms", "snes", "Zelda.sfc"), Title: "Zelda"}
	mame := &Game{Sys: "mame", Path: filepath.Join("C:", "roms", "arcade", "pang.zip"), Title: "Pang"}
	if a.needsPicture(snes, true) {
		t.Fatal("box art on: a console cover is left to it")
	}
	if !a.needsPicture(snes, false) || !a.needsPicture(mame, true) {
		t.Fatal("box art off, or a system it does not cover: SteamGridDB looks")
	}
	p, _ := a.artCache(snes)
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p+".none", nil, 0o644)
	if !a.needsPicture(snes, true) {
		t.Fatal("box art had no cover: SteamGridDB looks")
	}
	old := time.Now().Add(-artMissFor - time.Hour)
	os.Chtimes(p+".none", old, old)
	if a.needsPicture(snes, true) {
		t.Fatal("box art's miss has expired and it will ask again: SteamGridDB leaves it")
	}
	os.WriteFile(p, []byte("png"), 0o644)
	if a.needsPicture(snes, false) {
		t.Fatal("a downloaded cover is a picture")
	}
	if a.needsPicture(&Game{Sys: "mame", Image: "x.png"}, true) {
		t.Fatal("a game with a picture needs none")
	}
}
