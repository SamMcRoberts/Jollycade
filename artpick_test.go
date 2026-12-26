package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// pickApp is the three-game test library (Alpha has a picture beside its ROM, Beta and
// Gamma have nothing) with a SteamGridDB key, on a stand-in SteamGridDB that knows Beta.
func pickApp(t *testing.T) *App {
	a, _ := uiApp(t)
	withLibrary(t, a)
	srv := fakeSGDB(t)
	orig := srv.Config.Handler
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search/autocomplete/Beta" {
			w.Write([]byte(`{"success":true,"data":[{"id":1,"name":"Beta"}]}`))
			return
		}
		orig.ServeHTTP(w, r)
	})
	os.WriteFile(a.p(sgdbKeyFile), []byte(goodKey), 0o644)
	return a
}

func gameNamed(t *testing.T, a *App, title string) *Game {
	t.Helper()
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, g := range a.games {
		if g.Title == title {
			return g
		}
	}
	t.Fatalf("no game %q", title)
	return nil
}

type pickRow struct {
	N                   int
	Source              string
	Current, Auto, None bool
	Online              bool
}

// artPick asks the Choose Art route and returns its rows by kind.
func artPick(t *testing.T, a *App, query string) (map[string][]pickRow, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	a.hArtPick(w, httptest.NewRequest("GET", "/api/artpick?"+query, nil))
	var r struct {
		OK    bool
		Error string
		Notes []string
		Kinds []struct {
			Kind  string
			Cands []pickRow
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("%s: %v: %s", query, err, w.Body.String())
	}
	rows := map[string][]pickRow{}
	for _, k := range r.Kinds {
		rows[k.Kind] = k.Cands
	}
	return rows, map[string]any{"ok": r.OK, "error": r.Error, "notes": strings.Join(r.Notes, " ")}
}

// The whole of Choose Art without the page: what is on the disk is listed, the online
// look adds to it, a choice is copied to data\art\chosen and wins in the scan, the
// Automatic entry takes it out again, and nothing outside that folder is touched.
func TestChooseArt(t *testing.T) {
	a := pickApp(t)
	alpha, beta := gameNamed(t, a, "Alpha"), gameNamed(t, a, "Beta")
	alphaOwn := alpha.Image
	before, _ := os.ReadFile(alphaOwn)

	// Alpha: one picture, beside its ROM, showing and automatic
	rows, res := artPick(t, a, "id="+alpha.ID)
	if res["ok"] != true || len(rows["images"]) != 1 || rows["images"][0].Source != "With the ROMs" || !rows["images"][0].Current || !rows["images"][0].Auto || len(rows["marquees"]) != 0 {
		t.Fatalf("Alpha, on the disk: %+v %v", rows, res)
	}
	if _, ok := rows["bezels"]; ok {
		t.Fatalf("a console game was offered bezels: %+v", rows)
	}
	// Beta: nothing on the disk; online there are two tile pictures (the wide one first),
	// two heroes to make a marquee from, and the logo alone
	rows, _ = artPick(t, a, "id="+beta.ID)
	if len(rows["images"])+len(rows["marquees"]) != 0 {
		t.Fatalf("Beta, on the disk: %+v", rows)
	}
	rows, res = artPick(t, a, "id="+beta.ID+"&online=1")
	if len(rows["images"]) != 2 || len(rows["marquees"]) != 3 || !rows["images"][0].Online || rows["marquees"][2].Source != "SteamGridDB, logo alone" {
		t.Fatalf("Beta, online: %+v %v", rows, res)
	}
	// every candidate can be looked at
	for _, kind := range []string{"images", "marquees"} {
		for _, c := range rows[kind] {
			w := httptest.NewRecorder()
			a.hArtPick(w, httptest.NewRequest("GET", "/api/artpick?id="+beta.ID+"&pic="+strconv.Itoa(c.N), nil))
			if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/") {
				t.Fatalf("%s candidate %d cannot be looked at: %d %s", kind, c.N, w.Code, w.Header().Get("Content-Type"))
			}
			if kind == "marquees" {
				if cfg, _, err := image.DecodeConfig(bytes.NewReader(w.Body.Bytes())); err != nil || cfg.Width != marqueeW || cfg.Height != marqueeH {
					t.Fatalf("a marquee preview is %dx%d (%v), want the marquee's shape", cfg.Width, cfg.Height, err)
				}
			}
		}
	}
	// choose the wide tile picture; no scan is run for it
	a.mu.Lock()
	a.scanning = true // a scan asked for now would return at once without doing anything
	a.mu.Unlock()
	_, res = artPick(t, a, "id="+beta.ID+"&choose="+strconv.Itoa(rows["images"][0].N))
	a.mu.Lock()
	a.scanning = false
	a.mu.Unlock()
	if res["ok"] != true {
		t.Fatalf("choosing: %v", res)
	}
	chosen := filepath.Join(a.chosenRoot(), "nes", "images", "Beta.png")
	beta = gameNamed(t, a, "Beta")
	if !exists(chosen) || !samePath(beta.Image, chosen) || beta.Picked&pickedImage == 0 || beta.AutoImage != "" {
		t.Fatalf("after choosing: file there %v, game %+v", exists(chosen), beta)
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(mustRead(t, chosen))); err != nil || cfg.Width != 920 {
		t.Fatalf("the chosen file is not the wide picture: %v %v", cfg, err)
	}
	// a game with a choice is asked about each time, not kept by the browser for a day
	w := httptest.NewRecorder()
	a.hImg(w, httptest.NewRequest("GET", "/img?id="+beta.ID, nil))
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("the chosen picture is served with %q (%d)", w.Header().Get("Cache-Control"), w.Code)
	}
	// the list now shows the choice, and a "nothing" to go back to
	rows, _ = artPick(t, a, "id="+beta.ID)
	if len(rows["images"]) != 2 || rows["images"][0].Source != "Your choice" || !rows["images"][0].Current || !rows["images"][1].None || !rows["images"][1].Auto {
		t.Fatalf("Beta after choosing: %+v", rows["images"])
	}
	// make a marquee from a hero and the logo
	rows, _ = artPick(t, a, "id="+beta.ID+"&online=1")
	var hero pickRow
	for _, c := range rows["marquees"] {
		if c.Online && c.Source == "SteamGridDB" {
			hero = c
			break
		}
	}
	if _, res = artPick(t, a, "id="+beta.ID+"&choose="+strconv.Itoa(hero.N)); res["ok"] != true {
		t.Fatalf("choosing a marquee: %v", res)
	}
	mq := filepath.Join(a.chosenRoot(), "nes", "marquees", "Beta.jpg")
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(mustRead(t, mq))); err != nil || cfg.Width != marqueeW || cfg.Height != marqueeH {
		t.Fatalf("the chosen marquee: %v %v", cfg, err)
	}
	beta = gameNamed(t, a, "Beta")
	if !samePath(beta.Marquee, mq) || beta.Picked != pickedImage|pickedMarquee {
		t.Fatalf("the marquee was not taken: %+v", beta)
	}
	// Automatic takes the tile picture choice out again and leaves the marquee
	rows, _ = artPick(t, a, "id="+beta.ID)
	if _, res = artPick(t, a, "id="+beta.ID+"&choose="+strconv.Itoa(rows["images"][1].N)); res["ok"] != true {
		t.Fatalf("back to automatic: %v", res)
	}
	beta = gameNamed(t, a, "Beta")
	if exists(chosen) || beta.Image != "" || beta.Picked != pickedMarquee || !exists(mq) {
		t.Fatalf("after Automatic: file there %v, game %+v", exists(chosen), beta)
	}

	// Alpha: a second picture in the Art Folder wins by itself; choosing the one beside the
	// ROM puts that one back on top, as a copy
	art := filepath.Join(filepath.Dir(a.dir), "art")
	os.MkdirAll(filepath.Join(art, "nes", "images"), 0o755)
	os.WriteFile(filepath.Join(art, "nes", "images", "Alpha.png"), pngOf(40, 20, color.NRGBA{9, 9, 9, 255}), 0o644)
	a.setArtFolder(art)
	a.rescan()
	alpha = gameNamed(t, a, "Alpha")
	rows, _ = artPick(t, a, "id="+alpha.ID)
	if len(rows["images"]) != 2 || rows["images"][0].Source != "Your Art Folder" || !rows["images"][0].Auto || rows["images"][1].Source != "With the ROMs" || rows["images"][1].Current {
		t.Fatalf("Alpha with an Art Folder: %+v", rows["images"])
	}
	if _, res = artPick(t, a, "id="+alpha.ID+"&choose="+strconv.Itoa(rows["images"][1].N)); res["ok"] != true {
		t.Fatalf("choosing the picture beside the ROM: %v", res)
	}
	alpha = gameNamed(t, a, "Alpha")
	if !within(a.chosenRoot(), alpha.Image) || !bytes.Equal(mustRead(t, alpha.Image), before) || !exists(filepath.Join(art, "nes", "images", "Alpha.png")) {
		t.Fatalf("Alpha after choosing the ROM's picture: %+v", alpha)
	}
	if after, _ := os.ReadFile(alphaOwn); !bytes.Equal(before, after) {
		t.Fatal("the picture beside the ROM was changed")
	}
	// an out-of-date or made-up number chooses nothing
	if _, res = artPick(t, a, "id="+alpha.ID+"&choose=99"); res["ok"] != false {
		t.Fatalf("candidate 99: %v", res)
	}
	// two pages looking at two games do not put each other's lists out of date
	rowsA, _ := artPick(t, a, "id="+alpha.ID)
	artPick(t, a, "id="+beta.ID)
	var other pickRow
	for _, c := range rowsA["images"] {
		if !c.Current {
			other = c
		}
	}
	if _, res = artPick(t, a, "id="+alpha.ID+"&choose="+strconv.Itoa(other.N)); res["ok"] != true {
		t.Fatalf("choosing from Alpha's list after Beta's was opened: %v", res)
	}
	// a choice is shown without a scan: a scan must then find nothing to change
	for _, title := range []string{"Alpha", "Beta", "Gamma"} {
		was := *gameNamed(t, a, title)
		a.rescan()
		now := gameNamed(t, a, title)
		if now.Image != was.Image || now.Marquee != was.Marquee || now.Picked != was.Picked || now.AutoImage != was.AutoImage || now.AutoMarquee != was.AutoMarquee {
			t.Fatalf("%s as shown after choosing: %q %q %d %q %q; after a scan: %q %q %d %q %q", title, was.Image, was.Marquee, was.Picked, was.AutoImage, was.AutoMarquee, now.Image, now.Marquee, now.Picked, now.AutoImage, now.AutoMarquee)
		}
	}
	if !guarded["/api/artpick"] {
		t.Fatal("Choose Art is not behind the lock")
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// With no key and Artcade off there is nowhere to ask, and the page is told why.
func TestChooseArtSaysWhatWasNotAsked(t *testing.T) {
	a := pickApp(t)
	os.Remove(a.p(sgdbKeyFile))
	beta := gameNamed(t, a, "Beta")
	rows, res := artPick(t, a, "id="+beta.ID+"&online=1")
	if len(rows["images"])+len(rows["marquees"]) != 0 || !strings.Contains(res["notes"].(string), "no key yet") {
		t.Fatalf("no key: %+v %v", rows, res)
	}
	os.WriteFile(a.p(sgdbKeyFile), []byte(goodKey), 0o644)
	gamma := gameNamed(t, a, "Gamma") // the stand-in SteamGridDB does not know it
	if _, res = artPick(t, a, "id="+gamma.ID+"&online=1"); !strings.Contains(res["notes"].(string), "no game by this name or one near it") {
		t.Fatalf("an unknown game: %v", res)
	}
}

// A chosen bezel comes before every other bezel, and the lookup without the choice says
// what MAME would otherwise get.
func TestChosenBezelComesFirst(t *testing.T) {
	a := &App{dir: t.TempDir()}
	g := &Game{Sys: "mame", Path: filepath.Join("C:", "roms", "arcade", "pacman.zip"), Title: "Pac-Man"}
	found := filepath.Join(a.foundRoot(), "arcade", "bezels", "pacman.zip")
	chosen := filepath.Join(a.chosenRoot(), "arcade", "bezels", "pacman.zip")
	for _, p := range []string{found, chosen} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("zip"), 0o644)
	}
	if d := a.mameBezelDir(g); !samePath(d, filepath.Dir(chosen)) {
		t.Fatalf("MAME is pointed at %s", d)
	}
	if d := a.mameBezelDirFrom(g, false); !samePath(d, filepath.Dir(found)) {
		t.Fatalf("without the choice MAME would get %s", d)
	}
}

// Choose Art shows art from every SteamGridDB game of the exact name, whatever its year:
// a console port from years after the arcade game gets nothing from Find Missing Art,
// which goes by the year, and here the owner is looking and decides. Seen on a cabinet:
// Galaga for the Atari 7800 was told SteamGridDB had no game by that name.
func TestChooseArtShowsEverySameNamedGame(t *testing.T) {
	a := pickApp(t)
	c := &sgdbClient{key: goodKey}
	ms, err := c.sameName("Paperboy")
	if err != nil || len(ms) != 2 || ms[0].ID != 31 || ms[0].Year != 1999 || ms[1].ID != 30 || ms[1].Year != 1984 {
		t.Fatalf("the games named Paperboy: %+v %v", ms, err)
	}
	if id, _ := c.findGame("Paperboy", 2010); id != 0 {
		t.Fatalf("Find Missing Art took a Paperboy from years away: %d", id)
	}
	beta := gameNamed(t, a, "Beta")
	port := *beta
	port.Title, port.Year = "Paperboy", 2010
	_, notes := a.onlineCands(context.Background(), &port, nil)
	for _, n := range notes {
		if strings.Contains(n, "no game by this exact name") {
			t.Fatalf("a port from years later was told there is no such game: %v", notes)
		}
	}
}

// A ROM set's odd name for a game still finds its art. The same words in another order
// are the same game for Find Missing Art too ("007 - GoldenEye" is "GoldenEye 007").
// A name that is only near is never taken unseen: Choose Art shows what SteamGridDB's
// search offers, under SteamGridDB's own names, and the owner decides.
func TestOddlyNamedGamesFindArt(t *testing.T) {
	a := pickApp(t)
	var srv *httptest.Server
	base := strings.TrimSuffix(sgdbBase, "/")
	old := sgdbBase
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := func(v any) { json.NewEncoder(w).Encode(map[string]any{"success": true, "data": v}) }
		pic := func(name string, wd, h int) map[string]any {
			return map[string]any{"url": base + "/pic/" + name, "width": wd, "height": h, "mime": "image/png"}
		}
		switch r.URL.Path {
		case "/search/autocomplete/007 - GoldenEye":
			out([]any{map[string]any{"id": 77, "name": "GoldenEye 007", "release_date": 872467200}, map[string]any{"id": 78, "name": "GoldenEye: Rogue Agent"}})
		case "/search/autocomplete/Tetris Plus Deluxe": // nothing of the name or its words: only near
			out([]any{map[string]any{"id": 80, "name": "Tetris Plus", "release_date": 820454400}, map[string]any{"id": 81, "name": "Tetris DX"}})
		case "/grids/game/77", "/grids/game/80":
			out([]any{pic("grid", 920, 430)})
		case "/heroes/game/77", "/heroes/game/80", "/logos/game/77", "/logos/game/80", "/grids/game/81", "/heroes/game/81", "/logos/game/81":
			out([]any{})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	sgdbBase = srv.URL + "/"
	defer func() { sgdbBase = old }()

	c := &sgdbClient{key: goodKey}
	if id, err := c.findGame("007 - GoldenEye", 1997); id != 77 || err != nil {
		t.Fatalf("007 - GoldenEye: SteamGridDB game %d, %v; want GoldenEye 007", id, err)
	}
	if id, _ := c.findGame("Tetris Plus Deluxe", 1996); id != 0 {
		t.Fatalf("Find Missing Art took a near name unseen: %d", id)
	}
	if sgdbWords("007 - GoldenEye") != sgdbWords("GoldenEye 007") || sgdbWords("GoldenEye 007") == sgdbWords("GoldenEye: Rogue Agent") || sgdbWords("Contra") == sgdbWords("Contra III") {
		t.Fatal("sgdbWords does not tell the same words from other words")
	}
	beta := *gameNamed(t, a, "Beta")
	beta.Title, beta.Year = "Tetris Plus Deluxe", 1996
	cands, notes := a.onlineCands(context.Background(), &beta, nil)
	var got []string
	for _, c := range cands {
		got = append(got, c.kind+" "+c.source)
	}
	if len(got) != 1 || got[0] != "images SteamGridDB: Tetris Plus (1996)" || !strings.Contains(strings.Join(notes, " "), "nearest it has") {
		t.Fatalf("a near name in Choose Art: %v, notes %v", got, notes)
	}
}
