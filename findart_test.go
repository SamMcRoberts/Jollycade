package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer good") && !strings.HasPrefix(r.URL.Path, "/pic/") { // "good", or a full-length key that starts with it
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
	for _, p := range []string{filepath.Join("nes", "missed", "Contra (U).marquee.none"), filepath.Join("nes", "missed", "Contra (U).picture.none")} {
		if _, err := os.Stat(filepath.Join(a.foundRoot(), p)); err != nil {
			t.Errorf("missed marker %s: %v", p, err)
		}
	}
	if m, i, err := a.findArtFor(&sgdbClient{key: "bad"}, ct, true, true); m || i || err != nil {
		t.Errorf("a recent miss is not asked about again: %v %v %v", m, i, err)
	}
	old := time.Now().Add(-foundMissFor - time.Hour)
	os.Chtimes(filepath.Join(a.foundRoot(), "nes", "missed", "Contra (U).picture.none"), old, old)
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

// ---------- added when #35 was merged: a big library, a long run, a hostile picture ----------

// artLibrary is a library of n ROM games in the state a real one is in: some with a
// picture, some with a marquee, some with a downloaded cover, some box art had nothing
// for (lately, and long ago), some SteamGridDB or Artcade had nothing for (lately, and long ago),
// some MAME games with a bezel found.
func artLibrary(tb testing.TB, n int) *App {
	a := bigLibrary(tb, n)
	r := rand.New(rand.NewSource(7))
	r2 := rand.New(rand.NewSource(8))
	long := time.Now().Add(-foundMissFor - artMissFor - time.Hour)
	touch := func(p string, old bool) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, nil, 0o644)
		if old {
			os.Chtimes(p, long, long)
		}
	}
	for i, g := range a.games {
		if i%2 == 0 {
			g.Image = ""
		}
		switch i % 5 {
		case 0:
			g.Marquee = "/art/marquee.png"
		case 1:
			g.Marquee = g.Image // the tile picture standing in
		}
		if i%100 == 77 {
			g.Hidden = true
		}
		sys, name := artPlace(g)
		switch r.Intn(12) {
		case 0:
			touch(a.coverFile(g), false)
		case 1, 2:
			touch(a.coverFile(g)+".none", r.Intn(2) == 0)
		case 3, 4:
			touch(a.missFile(sys, name, "marquee")+".none", r.Intn(2) == 0)
		case 5, 6:
			touch(a.missFile(sys, name, "picture")+".none", r.Intn(2) == 0)
		case 7:
			touch(a.missFile(sys, name, "marquee")+".none", false)
			touch(a.missFile(sys, name, "picture")+".none", false)
		}
		switch r2.Intn(6) { // Artcade: asked lately or long ago; a bezel already found
		case 0:
			touch(a.missFile(sys, name, "artcade")+".none", r2.Intn(2) == 0)
		case 1:
			touch(filepath.Join(a.foundRoot(), sys, "bezels", name+".zip"), false)
		}
	}
	return a
}

// artWants reads each folder once for the whole library. It must give exactly what
// asking the disk about every game gives, with box art on and off, and with Artcade
// off, on alone, and on beside a SteamGridDB key.
func TestArtWantsMatchesTheDisk(t *testing.T) {
	a := artLibrary(t, 4000)
	for _, src := range []struct{ artcade, key bool }{{false, false}, {true, false}, {true, true}} {
		a.st.Artcade = src.artcade
		os.Remove(a.p(sgdbKeyFile))
		if src.key {
			os.WriteFile(a.p(sgdbKeyFile), []byte("k"), 0o644)
		}
		sgdb := !src.artcade || src.key
		for _, boxArt := range []bool{false, true} {
			a.st.Art = boxArt
			var wantM, wantI, wantB int
			var want []*Game
			for _, g := range a.games {
				if g.Hidden || isPC(g) {
					continue
				}
				sys, name := artPlace(g)
				ac := src.artcade && !missedRecently(a.missFile(sys, name, "artcade"))
				m := needsMarquee(g) && (sgdb && !missedRecently(a.missFile(sys, name, "marquee")) || ac)
				i := a.needsPicture(g, boxArt) && (sgdb && !missedRecently(a.missFile(sys, name, "picture")) || ac)
				b := ac && a.needsBezel(g)
				if m {
					wantM++
				}
				if i {
					wantI++
				}
				if b {
					wantB++
				}
				if m || i || b {
					want = append(want, g)
				}
			}
			m, i, b, games := a.artWants()
			if m != wantM || i != wantI || b != wantB || len(games) != len(want) {
				t.Fatalf("%+v, box art %v: artWants says %d marquees, %d pictures, %d bezels, %d games; the disk says %d, %d, %d, %d", src, boxArt, m, i, b, len(games), wantM, wantI, wantB, len(want))
			}
			for k := range games {
				if games[k] != want[k] {
					t.Fatalf("%+v, box art %v: game %d is %q, want %q", src, boxArt, k, games[k].Title, want[k].Title)
				}
			}
			if wantM == 0 || wantI == 0 || wantM == len(a.games) || wantI == len(a.games) {
				t.Fatalf("the test library is one-sided: %d marquees, %d pictures of %d", wantM, wantI, len(a.games))
			}
			if src.artcade && (wantB == 0 || wantB == len(a.games)/8) {
				t.Fatalf("the test library is one-sided: %d bezels for %d MAME games", wantB, len(a.games)/8)
			}
		}
	}
}

// Settings > Games asks what is missing every time it opens. Worst case: 60,000 games,
// none with any art.
func BenchmarkFindArtStatus60k(b *testing.B) {
	a := bigLibrary(b, 60000)
	for i, g := range a.games {
		g.Image = ""
		if i%4 == 0 { // box art had no cover for a quarter of them
			p := a.coverFile(g) + ".none"
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, nil, 0o644)
		}
		if i%5 == 0 { // and SteamGridDB nothing for a fifth
			sys, name := artPlace(g)
			os.MkdirAll(a.missDir(sys), 0o755)
			os.WriteFile(a.missFile(sys, name, "marquee")+".none", nil, 0o644)
		}
	}
	a.st.Art = true
	for _, artcade := range []bool{false, true} { // with Artcade on, bezels for the MAME games are counted too
		a.st.Artcade = artcade
		b.Run(map[bool]string{false: "SteamGridDB", true: "Artcade"}[artcade], func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				w := httptest.NewRecorder()
				a.hFindArt(w, httptest.NewRequest("GET", "/api/findart", nil))
			}
		})
	}
}

func BenchmarkBuildMarquee(b *testing.B) {
	noisy := func(w, h int) *image.NRGBA {
		r := rand.New(rand.NewSource(2))
		m := image.NewNRGBA(image.Rect(0, 0, w, h))
		r.Read(m.Pix)
		return m
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, noisy(3840, 1240), nil)
	hero, _ := jpeg.Decode(&buf)
	logo := noisy(1000, 400)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buildMarquee(hero, logo)
	}
}

// The logo goes over the hero by its own transparency: clear parts show the hero, solid
// parts cover it, and a half-clear part is half of each.
func TestBuildMarqueeBlendsLogoOverHero(t *testing.T) {
	hero := image.NewNRGBA(image.Rect(0, 0, 1920, 620))
	for i := 0; i < len(hero.Pix); i += 4 {
		hero.Pix[i], hero.Pix[i+3] = 200, 255 // red
	}
	logo := image.NewNRGBA(image.Rect(0, 0, 900, 300)) // thirds: clear, half-clear white, solid white
	for y := 0; y < 300; y++ {
		for x := 300; x < 900; x++ {
			al := uint8(255)
			if x < 600 {
				al = 128
			}
			logo.SetNRGBA(x, y, color.NRGBA{255, 255, 255, al})
		}
	}
	m := buildMarquee(hero, logo)
	box := fitRect(logo.Bounds(), image.Rect(marqueeW/2-560, 30, marqueeW/2+560, marqueeH-30))
	at := func(third int) color.RGBA { return m.RGBAAt(box.Min.X+box.Dx()*(2*third+1)/6, marqueeH/2) }
	near := func(got, want uint8) bool { return got >= want-3 && got <= want+3 }
	if c := at(0); !near(c.R, 200) || c.G > 3 || c.B > 3 {
		t.Errorf("under the clear part of the logo: %v, want the hero's red", c)
	}
	if c := at(1); !near(c.R, 228) || !near(c.G, 128) || !near(c.B, 128) {
		t.Errorf("under the half-clear part: %v, want half white over red", c)
	}
	if c := at(2); c.R < 252 || c.G < 252 || c.B < 252 {
		t.Errorf("under the solid part: %v, want white", c)
	}
	if c := m.RGBAAt(20, marqueeH/2); !near(c.R, 200) || c.G > 3 || c.A != 255 {
		t.Errorf("beside the logo: %v, want the hero's red", c)
	}
}

// A miss is noted in a folder the scan does not read, so it cannot make the next start
// scan the whole system again.
func TestFindArtMissLeavesScanAlone(t *testing.T) {
	fakeSGDB(t)
	roms, _ := fakePolycadeList(t)
	a := &App{dir: t.TempDir()}
	games, _ := a.scanRoots([]string{roms}, nil)
	var contra *Game
	for _, g := range games {
		if filepath.Base(g.Path) == "Contra (U).zip" {
			contra = g
		}
	}
	if contra == nil || len(a.scanFolders) == 0 {
		t.Fatalf("no Contra or no folders remembered: %v", a.scanFolders)
	}
	if m, i, err := a.findArtFor(&sgdbClient{key: "good"}, contra, true, true); m || i || err != nil {
		t.Fatalf("Contra has nothing on the stand-in server: %v %v %v", m, i, err)
	}
	if !missedRecently(a.missFile("nes", "Contra (U)", "marquee")) {
		t.Fatal("the miss was not noted")
	}
	for _, f := range a.scanFolders {
		if !f.unchanged() {
			t.Errorf("%s would be scanned again because of a miss", f.Key)
		}
	}
	// art that is found does change what the scan reads
	wj := &Game{Sys: "nes", Path: filepath.Join(roms, "nes", "Metroid (U).zip"), Title: "Windjammers"}
	if m, _, err := a.findArtFor(&sgdbClient{key: "good"}, wj, true, false); !m || err != nil {
		t.Fatalf("a marquee from the stand-in server: %v %v", m, err)
	}
	changed := 0
	for _, f := range a.scanFolders {
		if !f.unchanged() {
			changed++
		}
	}
	if changed != 1 {
		t.Errorf("found art should make its one system scan again, %d would", changed)
	}
}

// pngClaiming is the start of a PNG file that says it is w by h pixels.
func pngClaiming(w, h uint32) []byte {
	var hdr [13]byte
	binary.BigEndian.PutUint32(hdr[0:], w)
	binary.BigEndian.PutUint32(hdr[4:], h)
	hdr[8], hdr[9] = 8, 6 // 8 bits, RGBA
	b := []byte("\x89PNG\r\n\x1a\n")
	b = binary.BigEndian.AppendUint32(b, 13)
	chunk := append([]byte("IHDR"), hdr[:]...)
	b = append(b, chunk...)
	b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(chunk))
	return append(b, make([]byte, 200)...)
}

// A picture that claims to be enormous is refused before memory is set aside for it,
// and one listed as enormous is never asked for.
func TestFindArtRefusesHugePictures(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngClaiming(60000, 60000)) // 14 GB if it were opened
	}))
	defer srv.Close()
	old := sgdbGap
	sgdbGap = 0
	defer func() { sgdbGap = old }()
	c := &sgdbClient{}
	if img, _, _, err := c.download(srv.URL + "/huge.png"); err == nil || img != nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("a 60000 x 60000 picture: %v", err)
	}
	if asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
	pics := []sgdbImage{{URL: "big", Width: 60000, Height: 60000}, {URL: "ok", Width: 1920, Height: 620}}
	if p := closestTo(pics, 1, 0); p == nil || p.URL != "ok" {
		t.Fatalf("a picture listed as 60000 x 60000 was chosen: %+v", p)
	}
	if p := closestTo(pics[:1], 1, 0); p != nil {
		t.Fatalf("the only picture is too large, so there is none: %+v", p)
	}
}

// findLibrary is n arcade games with no art, a key, and a page listening for events.
func findLibrary(t *testing.T, n int) (*App, chan string) {
	a := &App{dir: t.TempDir(), subs: map[chan string]bool{}, byID: map[string]*Game{}}
	a.st.Plays, a.st.Fav = map[string]*PlayStat{}, map[string]bool{}
	os.MkdirAll(a.p("data"), 0o755)
	os.WriteFile(a.p(sgdbKeyFile), []byte("\ufeffgood\r\n"), 0o644)
	var games []*Game
	for i := 0; i < n; i++ {
		p := filepath.Join("C:", "roms", "arcade", fmt.Sprintf("game%04d.zip", i))
		title := fmt.Sprintf("Qwxzy %04d", i)
		games = append(games, &Game{ID: gameID(p), Sys: "mame", Path: p, Title: title, Sort: title, PrimAll: true, PrimSys: true})
	}
	a.setGames(games, nil)
	ch := make(chan string, 64) // as /api/events makes them
	a.subs[ch] = true
	return a, ch
}

// lastEvent reads what the page was sent and returns the "done" event. It fails when the
// listener was closed for falling behind.
func lastEvent(t *testing.T, a *App, ch chan string) (done map[string]any, events int) {
	t.Helper()
	a.subsMu.Lock()
	open := a.subs[ch]
	a.subsMu.Unlock()
	if !open {
		t.Fatal("the page's event stream was closed: progress came faster than a page can read it")
	}
	for {
		select {
		case s := <-ch:
			events++
			var e struct {
				Type string
				Data map[string]any
			}
			json.Unmarshal([]byte(s), &e)
			if e.Type == "findart" && e.Data["done"] == true {
				done = e.Data
			}
		default:
			if done == nil {
				t.Fatalf("no done event among %d", events)
			}
			return
		}
	}
}

// A run over many games must not drown the page in progress events (a listener that
// falls 64 behind is closed), and a second run asks about none of the games it has
// just been told SteamGridDB does not have.
func TestFindMissingArtRunsQuietly(t *testing.T) {
	fakeSGDB(t)
	a, ch := findLibrary(t, 600)
	if m, i, _, _ := a.artWants(); m != 600 || i != 600 {
		t.Fatalf("before: %d marquees, %d pictures to look up", m, i)
	}
	a.findMissingArt()
	done, events := lastEvent(t, a, ch)
	if done["looked"] != float64(600) || done["marquees"] != float64(0) || done["error"] != nil || done["stopped"] != nil {
		t.Fatalf("first run: %v", done)
	}
	if events > 64 {
		t.Fatalf("%d events for one run", events)
	}
	if m, i, _, games := a.artWants(); m != 0 || i != 0 || len(games) != 0 {
		t.Fatalf("after: %d marquees, %d pictures, %d games still to look up", m, i, len(games))
	}
	w := httptest.NewRecorder()
	a.hFindArt(w, httptest.NewRequest("GET", "/api/findart", nil))
	var st map[string]any
	json.Unmarshal(w.Body.Bytes(), &st)
	if st["key"] != true || st["busy"] != false || st["marquees"] != float64(0) || st["images"] != float64(0) {
		t.Fatalf("Settings is told: %v", st)
	}
	a.findMissingArt()
	if done, _ := lastEvent(t, a, ch); done["looked"] != float64(0) {
		t.Fatalf("second run looked games up again: %v", done)
	}
}

// Stop ends the run after the game it is on, keeps what was found, and says so.
func TestFindMissingArtStops(t *testing.T) {
	srv := fakeSGDB(t)
	a, ch := findLibrary(t, 50)
	orig := srv.Config.Handler
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "0002") { // the third game: the owner chooses Stop
			a.hFindArt(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/findart?stop=1", nil))
		}
		orig.ServeHTTP(w, r)
	})
	a.findMissingArt()
	done, _ := lastEvent(t, a, ch)
	if done["stopped"] != true || done["looked"] != float64(3) || done["error"] != nil {
		t.Fatalf("stopped on the third game: %v", done)
	}
	// and the next run starts clean, not already stopped
	a.findMissingArt()
	if done, _ := lastEvent(t, a, ch); done["stopped"] != nil || done["looked"] != float64(47) {
		t.Fatalf("the run after a stop: %v", done)
	}
}

// ---------- 2.6.1: the key is entered in Settings, and the file's name is forgiving ----------

const goodKey = "good0123456789abcdef0123456789ab" // 32, as SteamGridDB's are

// The key file is found under its documented name and with the hyphen left out (the name
// used to be shown wrapped at the hyphen), and what Notepad or a paste adds is dropped.
func TestSGDBKeyFileNames(t *testing.T) {
	a := &App{dir: t.TempDir()}
	if k := a.sgdbKey(); k != "" {
		t.Fatalf("no file, but a key: %q", k)
	}
	os.WriteFile(a.p("steamgriddbkey.txt"), []byte("\ufeff \"second\"\r\n"), 0o644)
	if k := a.sgdbKey(); k != "second" {
		t.Fatalf("the name without its hyphen: %q", k)
	}
	os.WriteFile(a.p(sgdbKeyFile), []byte("  \r\n"), 0o644) // an empty file does not hide the other
	if k := a.sgdbKey(); k != "second" {
		t.Fatalf("an empty key file: %q", k)
	}
	os.WriteFile(a.p(sgdbKeyFile), []byte("first\n"), 0o644)
	if k := a.sgdbKey(); k != "first" {
		t.Fatalf("the documented name comes first: %q", k)
	}
}

// Settings > Games > SteamGridDB Key: only a key SteamGridDB accepts is saved, it goes in
// the documented file, and nothing about it is written to the log.
func TestFindArtKeySave(t *testing.T) {
	srv := fakeSGDB(t)
	a := &App{dir: t.TempDir()}
	os.MkdirAll(a.p("data"), 0o755)
	logTo, _ := os.Create(filepath.Join(t.TempDir(), "log"))
	logMu.Lock()
	oldLog := logFile
	logFile = logTo
	logMu.Unlock()
	defer func() { logMu.Lock(); logFile = oldLog; logMu.Unlock(); logTo.Close() }()
	send := func(method, body string) map[string]any {
		w := httptest.NewRecorder()
		a.hFindArtKey(w, httptest.NewRequest(method, "/api/findartkey", strings.NewReader(body)))
		var r map[string]any
		json.Unmarshal(w.Body.Bytes(), &r)
		return r
	}
	saved := func() string { b, _ := os.ReadFile(a.p(sgdbKeyFile)); return string(b) }
	for name, body := range map[string]string{
		"not a key at all":  `{"key":"hello"}`,
		"a pasted sentence": `{"key":"my key is good0123456789abcdef0123456789ab"}`,
		"nothing":           `{"key":"  "}`,
		"not JSON":          `good0123456789abcdef0123456789ab`,
		"refused":           `{"key":"bad00123456789abcdef0123456789ab"}`,
	} {
		if r := send("POST", body); r["ok"] != false || r["error"] == "" || saved() != "" {
			t.Fatalf("%s: %v, file %q", name, r, saved())
		}
	}
	if r := send("GET", ""); r["ok"] != false || saved() != "" {
		t.Fatalf("a GET saved a key: %v", r)
	}
	if r := send("POST", `{"key":"bad00123456789abcdef0123456789ab"}`); !strings.Contains(r["error"].(string), "did not accept") {
		t.Fatalf("a refused key should say so: %v", r)
	}
	// SteamGridDB cannot be reached: the answer is not known, so nothing is saved and it says why
	base := sgdbBase
	sgdbBase = "http://127.0.0.1:1"
	if r := send("POST", `{"key":"`+goodKey+`"}`); r["ok"] != false || !strings.Contains(r["error"].(string), "Could not reach") || saved() != "" {
		t.Fatalf("offline: %v, file %q", r, saved())
	}
	sgdbBase = base
	// a server that answers 404 to everything has said nothing about the key
	orig := srv.Config.Handler
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
	if r := send("POST", `{"key":"`+goodKey+`"}`); r["ok"] != false || saved() != "" {
		t.Fatalf("a 404 counted as a yes: %v", r)
	}
	srv.Config.Handler = orig
	// accepted: saved, as pasted with quotes and a line end around it
	if r := send("POST", `{"key":" \"`+goodKey+`\"\r\n"}`); r["ok"] != true {
		t.Fatalf("a good key: %v", r)
	}
	if saved() != goodKey+"\r\n" || a.sgdbKey() != goodKey {
		t.Fatalf("saved %q, read back %q", saved(), a.sgdbKey())
	}
	// a refused key afterwards leaves the saved one alone
	if r := send("POST", `{"key":"bad00123456789abcdef0123456789ab"}`); r["ok"] != false || a.sgdbKey() != goodKey {
		t.Fatalf("a refused key replaced the saved one: %v %q", r, a.sgdbKey())
	}
	logged, _ := os.ReadFile(logTo.Name())
	if s := string(logged); !strings.Contains(s, "checked and saved") || strings.Contains(s, "good0123") || strings.Contains(s, "bad0012") {
		t.Fatalf("the log should say a key was saved and never show one: %s", s)
	}
	if !guarded["/api/findartkey"] {
		t.Fatal("saving a key is not behind the lock")
	}
}

// ---------- 2.7.1: from the first real run on a 61,000-file library ----------

// Versions of one game share a title and sit together in the list. The first one asks
// SteamGridDB; the rest use what it was told, so the requests do not grow with the copies.
func TestFindMissingArtAsksOncePerTitle(t *testing.T) {
	srv := fakeSGDB(t)
	a, ch := findLibrary(t, 0)
	var games []*Game
	for i := 0; i < 5; i++ {
		p := filepath.Join("C:", "roms", "neogeo", fmt.Sprintf("Windjammers (v%d).zip", i))
		games = append(games, &Game{ID: gameID(p), Sys: "mame", Path: p, Title: "Windjammers", Sort: "windjammers", PrimSys: i == 0, PrimAll: i == 0})
	}
	a.setGames(games, nil)
	var mu sync.Mutex
	asked := map[string]int{}
	orig := srv.Config.Handler
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		mu.Unlock()
		orig.ServeHTTP(w, r)
	})
	a.findMissingArt()
	done, _ := lastEvent(t, a, ch)
	if done["marquees"] != float64(5) || done["images"] != float64(5) || done["error"] != nil {
		t.Fatalf("five versions of one game: %v", done)
	}
	total := 0
	for p, n := range asked {
		total += n
		if n != 1 {
			t.Errorf("%s was asked for %d times", p, n)
		}
	}
	if total > 7 { // one search, three lists, a hero, a logo, a tile picture
		t.Errorf("%d requests for one title: %v", total, asked)
	}
	var first []byte
	for i := 0; i < 5; i++ {
		b := mustRead(t, filepath.Join(a.foundRoot(), "neogeo", "marquees", fmt.Sprintf("Windjammers (v%d).jpg", i)))
		if i == 0 {
			first = b
		} else if !bytes.Equal(b, first) {
			t.Errorf("version %d got a different marquee", i)
		}
		if !exists(filepath.Join(a.foundRoot(), "neogeo", "images", fmt.Sprintf("Windjammers (v%d).png", i))) {
			t.Errorf("version %d got no tile picture", i)
		}
	}
	// the memory is short: it does not grow with the library
	c := &sgdbClient{key: "good"}
	for id := 1; id <= 500; id++ {
		c.artOf(id)
	}
	if len(c.arts) != sgdbRemember || len(c.seen) != sgdbRemember || c.arts[500] == nil || c.arts[1] != nil {
		t.Fatalf("the run remembers %d games (%d in order), want the last %d", len(c.arts), len(c.seen), sgdbRemember)
	}
}

// A picture larger than the download allows is refused as too big. It used to be cut off
// at the limit and handed on, and then failed to open on every run.
func TestGetArtRefusesNotTruncates(t *testing.T) {
	big := pngOf(600, 600, color.NRGBA{1, 2, 3, 255})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(big)
	}))
	defer srv.Close()
	if b, _, err := getArtMax(context.Background(), srv.Client(), srv.URL, int64(len(big))); err != nil || len(b) != len(big) {
		t.Fatalf("a picture exactly at the limit: %d bytes, %v", len(b), err)
	}
	if b, _, err := getArtMax(context.Background(), srv.Client(), srv.URL, int64(len(big))-1); !errors.Is(err, errArtTooBig) || b != nil {
		t.Fatalf("a picture one byte over the limit: %d bytes, %v", len(b), err)
	}
}

// A hero that comes down damaged is passed over for the next nearest, and the marquee is
// still made with a hero. The same for a tile picture. On the real run 21 games failed on
// a cut-off hero, and would have failed again on every run.
func TestSGDBPassesOverDamagedPictures(t *testing.T) {
	srv := fakeSGDB(t)
	orig := srv.Config.Handler
	whole := pngOf(1920, 620, color.NRGBA{0, 0, 200, 255})
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pic := func(name string, wd, h int) map[string]any {
			return map[string]any{"url": srv.URL + "/pic/" + name, "width": wd, "height": h, "mime": "image/png"}
		}
		switch r.URL.Path {
		case "/heroes/game/1": // nearest the marquee's shape first: cut off, then gone, then whole
			json.NewEncoder(w).Encode(map[string]any{"success": true, "data": []any{pic("cut", 3840, 720), pic("gone", 3840, 800), pic("whole", 1920, 620)}})
		case "/grids/game/1":
			json.NewEncoder(w).Encode(map[string]any{"success": true, "data": []any{pic("cut", 920, 430), pic("grid", 460, 215)}})
		case "/pic/cut":
			w.Header().Set("Content-Type", "image/png")
			w.Write(whole[:len(whole)/2])
		case "/pic/gone":
			w.WriteHeader(404)
		case "/pic/whole":
			w.Header().Set("Content-Type", "image/png")
			w.Write(whole)
		default:
			orig.ServeHTTP(w, r)
		}
	})
	a := &App{dir: t.TempDir()}
	g := &Game{Sys: "mame", Path: filepath.Join("C:", "roms", "neogeo", "wjammers.zip"), Title: "Windjammers"}
	m, i, err := a.findArtFor(&sgdbClient{key: "good"}, g, true, true)
	if !m || !i || err != nil {
		t.Fatalf("with damaged pictures listed first: marquee %v, picture %v, %v", m, i, err)
	}
	mq, _, err := image.Decode(bytes.NewReader(mustRead(t, filepath.Join(a.foundRoot(), "neogeo", "marquees", "wjammers.jpg"))))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := mq.At(40, 180).RGBA(); b>>8 < 150 || r>>8 > 60 || g>>8 > 60 {
		t.Fatalf("the marquee was made without the whole hero: the corner is %d %d %d", r>>8, g>>8, b>>8)
	}
	// every hero damaged: the logo alone, and no error to come back to on every run
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pic/hero" || r.URL.Path == "/pic/hero-square" {
			w.Header().Set("Content-Type", "image/png")
			w.Write(whole[:len(whole)/2])
			return
		}
		orig.ServeHTTP(w, r)
	})
	b := &App{dir: t.TempDir()}
	if m, _, err := b.findArtFor(&sgdbClient{key: "good"}, g, true, false); !m || err != nil {
		t.Fatalf("with every hero damaged: marquee %v, %v", m, err)
	}
}

// A lookup that was under way when Jollycade stopped (closed, updated, power cut) is
// noted in the saved state and carried on at the next start. Finishing or Stop ends it;
// a run that stopped because nothing could be reached is tried again.
func TestFindMissingArtCarriesOn(t *testing.T) {
	srv := fakeSGDB(t)
	a, ch := findLibrary(t, 30)
	noted := func() bool {
		var st State
		json.Unmarshal(mustRead(t, a.p("data", "state.json")), &st)
		return st.FindRun
	}
	// while a run is going, the note is on the disk
	orig := srv.Config.Handler
	during := false
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "0010") {
			during = noted()
		}
		orig.ServeHTTP(w, r)
	})
	a.findMissingArt()
	if done, _ := lastEvent(t, a, ch); done["looked"] != float64(30) || !during || noted() || a.st.FindRun {
		t.Fatalf("a whole run: %v, noted during %v, noted after %v", done, during, noted())
	}
	srv.Config.Handler = orig

	// Jollycade stopped part way through an earlier run: 12 games done, the note left behind
	b, ch := findLibrary(t, 30)
	a = b
	for _, g := range b.games[:12] {
		sys, name := artPlace(g)
		writeFileAtomic(b.missFile(sys, name, "marquee")+".none", nil)
		writeFileAtomic(b.missFile(sys, name, "picture")+".none", nil)
	}
	b.setFindRun(true)
	if !noted() {
		t.Fatal("the note was not saved")
	}
	b.resumeFindArt()
	for i := 0; i < 500 && b.getFindRunning(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if done, _ := lastEvent(t, b, ch); done["looked"] != float64(18) || noted() {
		t.Fatalf("carried on: %v (want the 18 games that were left), noted after %v", done, noted())
	}
	// with no note, a start does nothing
	b.resumeFindArt()
	if b.getFindRunning() {
		t.Fatal("a lookup started by itself with nothing to carry on")
	}

	// the owner's Stop ends the run for good
	c, ch := findLibrary(t, 30)
	a = c
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.findStop.Store(true)
		orig.ServeHTTP(w, r)
	})
	c.findMissingArt()
	if done, _ := lastEvent(t, c, ch); done["stopped"] != true || noted() {
		t.Fatalf("after Stop: %v, noted %v", done, noted())
	}
	srv.Config.Handler = orig

	// nothing could be reached: the run gives up, and the note stays for the next start
	d, ch := findLibrary(t, 30)
	a = d
	sgdbBase = "http://127.0.0.1:1/"
	d.findMissingArt()
	if done, _ := lastEvent(t, d, ch); done["error"] == nil || !noted() {
		t.Fatalf("offline: %v, noted %v", done, noted())
	}
	// and a key that has since been taken away ends it without a run
	os.Remove(d.p(sgdbKeyFile))
	d.resumeFindArt()
	if noted() || d.getFindRunning() {
		t.Fatal("carried on with no key")
	}
}
