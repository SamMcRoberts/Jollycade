package main

// Tests for the 2.5.5 speed work. Each change either has a test here that fails without it, or
// keeps giving the same answer as the code it replaced (held to a reference copy of that code).

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// bigLibrary is a made-up library of n games, as the largest real one is: about 60,000.
func bigLibrary(tb testing.TB, n int) *App {
	a := &App{dir: tb.TempDir(), subs: map[chan string]bool{}, byID: map[string]*Game{}}
	a.st.Plays, a.st.Fav = map[string]*PlayStat{}, map[string]bool{}
	os.MkdirAll(a.p("data"), 0o755)
	syss := []string{"nes", "snes", "genesis", "mame", "psx", "gba", "n64", "gb"}
	words := []string{"Super", "Mario", "Sonic", "Street", "Fighter", "Mega", "Man", "Final", "Fantasy", "Zelda", "Legend", "Contra", "Metal", "Slug", "Dragon", "Quest", "Castle", "Tetris", "Racer", "World"}
	r := rand.New(rand.NewSource(1))
	games := make([]*Game, n)
	for i := range games {
		sys := syss[i%len(syss)]
		title := fmt.Sprintf("%s %s %s %d", words[r.Intn(20)], words[r.Intn(20)], words[r.Intn(20)], i)
		p := filepath.Join("C:/ROMs", sys, title+".zip")
		games[i] = &Game{ID: gameID(p), Sys: sys, Title: title, Tags: "(USA) (Rev 1)", Key: normKey(title), Sort: title, PrimAll: true, PrimSys: true, Path: p, Image: "/art/" + title + ".png"}
	}
	a.setGames(games, nil)
	return a
}

func gamesAnswer(t testing.TB, a *App, query string) map[string]any {
	w := httptest.NewRecorder()
	a.hGames(w, httptest.NewRequest("GET", "/api/games?"+query, nil))
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("games?%s did not answer JSON: %v\n%.300s", query, err, w.Body.String())
	}
	return m
}

// The search box asks only how many games match while a name is typed. The number must be the
// length of the list the same question gives.
func TestGamesCount(t *testing.T) {
	a := bigLibrary(t, 3000)
	a.st.Fav[a.games[5].ID], a.st.Fav[a.games[900].ID] = true, true
	a.st.Plays[a.games[7].ID] = &PlayStat{Last: 5}
	for _, q := range []string{"all=1", "all=1&q=mario", "all=1&q=MARIO+1", "q=zelda&sys=nes", "all=1&q=nothing+like+this", "view=fav", "view=recent", "sys=snes"} {
		rows, _ := gamesAnswer(t, a, q)["rows"].([]any)
		m := gamesAnswer(t, a, q+"&count=1")
		if _, has := m["rows"]; has {
			t.Fatalf("games?%s&count=1 sent the rows as well", q)
		}
		if n, ok := m["count"].(float64); !ok || int(n) != len(rows) {
			t.Fatalf("games?%s: count says %v, the list has %d", q, m["count"], len(rows))
		}
	}
	if n := gamesAnswer(t, a, "all=1&q=mario&count=1")["count"].(float64); n == 0 || n == 3000 {
		t.Fatalf("searching for mario matched %v of 3000", n)
	}
}

// The list is written out by hand for speed. It must stay what encoding/json would send, whatever
// is in a title.
func TestGamesListIsValidJSON(t *testing.T) {
	a := &App{dir: t.TempDir(), subs: map[chan string]bool{}, byID: map[string]*Game{}}
	a.st.Plays, a.st.Fav, a.st.Beaten = map[string]*PlayStat{}, map[string]bool{}, map[string]bool{"b": true}
	a.st.Art = true
	titles := []string{`Plain`, `He said "hi"`, `back\slash`, "tab\there", "new\nline", "bell\x07", "nul\x00", "Pokémon – ポケモン", "bad\xffutf8", "half\xe3\x83", `</script><b>&amp;`, "\u2028 line sep", "", "emoji 🎮"}
	var games []*Game
	for i, s := range titles {
		g := &Game{ID: string(rune('a' + i)), Sys: "nes", Title: s, Tags: "(" + s + ")", PrimAll: true, PrimSys: true}
		if i%3 == 0 {
			g.Image = "x.png"
		}
		games = append(games, g)
	}
	a.setGames(games, nil)
	got := gamesAnswer(t, a, "all=1")
	var rows [][7]any
	for i, g := range games {
		img, done := 2, 0 // 2: no picture, but box art is on and nes has covers
		if g.Image != "" {
			img = 1
		}
		if g.ID == "b" {
			done = 1
		}
		_ = i
		rows = append(rows, [7]any{g.ID, g.Title, g.Tags, g.Sys, img, done, 0})
	}
	b, _ := json.Marshal(map[string]any{"rows": rows})
	var want map[string]any
	json.Unmarshal(b, &want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the hand-written list differs from encoding/json:\n got %v\nwant %v", got, want)
	}
	if empty := gamesAnswer(t, a, "all=1&q=zzzz"); len(empty["rows"].([]any)) != 0 {
		t.Fatalf("an empty list must still be a list: %v", empty)
	}
}

// shrinkReference is the resizer as it was up to 2.5.4, kept to check the faster one against.
func shrinkReference(img image.Image, w, h int) *image.RGBA {
	b := img.Bounds()
	src, ok := img.(*image.RGBA)
	if !ok || b.Min != (image.Point{}) {
		src = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	}
	sw, sh := b.Dx(), b.Dy()
	mid := make([]float32, w*sh*4)
	across(sw, w, func(x, from int, weight float32) {
		for y := 0; y < sh; y++ {
			s, d := src.Pix[y*src.Stride+from*4:], mid[(y*w+x)*4:]
			for c := 0; c < 4; c++ {
				d[c] += float32(s[c]) * weight
			}
		}
	})
	sum := make([]float32, w*h*4)
	across(sh, h, func(y, from int, weight float32) {
		s, d := mid[from*w*4:(from+1)*w*4], sum[y*w*4:(y+1)*w*4]
		for i, v := range s {
			d[i] += v * weight
		}
	})
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, v := range sum {
		out.Pix[i] = uint8(min(255, v+0.5))
	}
	return out
}

func noisePicture(kind string, w, h int, seed int64) image.Image {
	r := rand.New(rand.NewSource(seed))
	switch kind {
	case "nrgba": // a PNG with see-through parts
		m := image.NewNRGBA(image.Rect(0, 0, w, h))
		r.Read(m.Pix)
		return m
	case "ycbcr": // a JPEG
		m := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
		r.Read(m.Y)
		r.Read(m.Cb)
		r.Read(m.Cr)
		return m
	case "offset": // a picture whose corner is not at 0,0
		m := image.NewRGBA(image.Rect(7, 3, 7+w, 3+h))
		r.Read(m.Pix)
		return m
	}
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	r.Read(m.Pix)
	return m
}

func TestShrinkMatchesReference(t *testing.T) {
	for i, c := range []struct {
		kind       string
		w, h, x, y int
	}{
		{"rgba", 2000, 1500, 480, 360}, {"rgba", 1001, 777, 333, 258}, {"nrgba", 640, 480, 479, 359}, {"ycbcr", 1280, 720, 720, 405},
		{"offset", 900, 300, 100, 33}, {"rgba", 5, 3, 1, 1}, {"rgba", 300, 2, 100, 1}, {"nrgba", 1920, 1080, 960, 540},
	} {
		img := noisePicture(c.kind, c.w, c.h, int64(i))
		got, want := shrink(img, c.x, c.y), shrinkReference(img, c.x, c.y)
		if got.Bounds() != want.Bounds() || !reflect.DeepEqual(got.Pix, want.Pix) {
			t.Fatalf("%s %dx%d to %dx%d: the faster resizer gives different pixels", c.kind, c.w, c.h, c.x, c.y)
		}
	}
}

// A picture that needs no small copy is remembered on disk, so the next start does not open and
// measure it again; one whose copy could not be written is not written off.
func TestThumbRemembersOriginals(t *testing.T) {
	a := &App{dir: t.TempDir()}
	small := filepath.Join(a.dir, "small.png")
	writeNoisePNG(t, small, 300, 200)
	if got := a.thumb(small, 480, false); got != small {
		t.Fatalf("a small picture got a copy: %s", got)
	}
	marks, _ := filepath.Glob(a.p("data", "thumbs", "*.orig"))
	if len(marks) != 1 {
		t.Fatalf("no note was kept that the original is the one to use: %v", marks)
	}
	// after a restart the note alone decides: a picture that would get a copy, noted as needing
	// none, is served as it is and not opened
	noted := filepath.Join(a.dir, "noted.png")
	writeNoisePNG(t, noted, 1600, 1200)
	st, _ := os.Stat(noted)
	os.WriteFile(a.p("data", "thumbs", thumbKey(noted, st, 480, false)+".orig"), nil, 0o644)
	if got := a.thumb(noted, 480, false); got != noted {
		t.Fatalf("a picture noted as needing no copy got %s", got)
	}
	big := filepath.Join(a.dir, "big.png")
	writeNoisePNG(t, big, 1600, 1200)
	if got := a.thumb(big, 480, false); got == big || !exists(got) {
		t.Fatalf("a large picture got no copy: %s", got)
	}
	if marks, _ := filepath.Glob(a.p("data", "thumbs", "*.orig")); len(marks) != 2 {
		t.Fatalf("a picture with a copy was also noted as needing none: %v", marks)
	}
}

func writeNoisePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, noisePicture("rgba", w, h, 9)); err != nil {
		t.Fatal(err)
	}
}

// A start that finds every folder as it was must not write the whole library cache out again
// (23 MB, flushed to disk, for 60,000 games). Anything that changes the library must.
func TestCacheIsLeftAloneWhenNothingChanged(t *testing.T) {
	noPolycadeList(t)
	roms := filepath.Join(t.TempDir(), "roms")
	writeTree(t, roms, map[string]string{"nes/Contra (USA).nes": "rom", "nes/Metroid (USA).nes": "rom", "snes/ActRaiser (USA).sfc": "rom"})
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "data"), 0o755)
	start := func() *App {
		a := &App{dir: dir, byID: map[string]*Game{}, subs: map[chan string]bool{}}
		a.cfg.RomRoots, a.cfg.NoPC = []string{roms}, true
		a.loadCache()
		return a
	}
	cache := filepath.Join(dir, "data", "library.gob")
	written := func() time.Time {
		st, err := os.Stat(cache)
		if err != nil {
			t.Fatal(err)
		}
		return st.ModTime()
	}
	a := start()
	a.rescan()
	if len(a.games) != 3 {
		t.Fatalf("%d games, want 3", len(a.games))
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(cache, old, old)
	first := written()

	a = start() // the next start: everything is as it was
	a.rescan()
	if len(a.games) != 3 || !written().Equal(first) {
		t.Fatalf("an unchanged library was written out again (%d games)", len(a.games))
	}
	a.rescan() // and a rescan from Settings
	if !written().Equal(first) {
		t.Fatal("a rescan that found nothing new wrote the cache again")
	}

	writeTree(t, roms, map[string]string{"nes/Zelda (USA).nes": "rom"})
	a.rescan()
	if len(a.games) != 4 || written().Equal(first) {
		t.Fatalf("a new ROM was not saved to the cache (%d games)", len(a.games))
	}
	os.Chtimes(cache, old, old)
	os.RemoveAll(filepath.Join(roms, "snes")) // a whole system folder gone: every folder left is unchanged
	a.rescan()
	if len(a.games) != 3 || written().Equal(first) {
		t.Fatalf("a removed system folder was not saved to the cache (%d games)", len(a.games))
	}
	if b := start(); len(b.games) != 3 {
		t.Fatalf("the saved cache holds %d games, want 3", len(b.games))
	}
}

// Saves made at the same moment are written outside the state lock. Whatever order the writes
// come in, the file must end up holding the newest state, never an older one over a newer one.
func TestStateSavesLandInOrder(t *testing.T) {
	a := &App{dir: t.TempDir()}
	os.MkdirAll(a.p("data"), 0o755)
	a.st.Fav, a.st.Plays = map[string]bool{}, map[string]*PlayStat{}
	for round := 0; round < 20; round++ {
		var wg sync.WaitGroup
		for i := 0; i < 16; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				a.stMu.Lock()
				a.st.Saver++
				a.st.Fav[fmt.Sprint(round, "-", i)] = true
				a.saveStateUnlock()
			}()
		}
		wg.Wait()
		b, err := os.ReadFile(a.p("data", "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		var st State
		if err := json.Unmarshal(b, &st); err != nil {
			t.Fatal(err)
		}
		if want := (round + 1) * 16; st.Saver != want || len(st.Fav) != want {
			t.Fatalf("round %d: state.json holds save %d with %d favourites, want %d: an older save was written over a newer one", round, st.Saver, len(st.Fav), want)
		}
	}
	// and the rule itself, without leaving it to timing: an older picture arriving after a newer one is dropped
	a.writeState(a.stSeq+2, []byte(`{"saverMinutes":777}`))
	a.writeState(a.stSeq+1, []byte(`{"saverMinutes":666}`))
	if b, _ := os.ReadFile(a.p("data", "state.json")); !strings.Contains(string(b), "777") {
		t.Fatalf("an older save was written over a newer one: %s", b)
	}
	a.stSeq += 2
	// the save a caller keeps the lock for still works, and still counts
	a.stMu.Lock()
	a.st.Saver = -1
	a.saveState()
	a.stMu.Unlock()
	b, _ := os.ReadFile(a.p("data", "state.json"))
	if !strings.Contains(string(b), `"saverMinutes":-1`) {
		t.Fatalf("saveState did not write: %s", b)
	}
}

// A cover is fetched for a tile. When the tile is gone the fetch must stop at once: waiting its
// turn, or asking the server, it was holding one of the page's few connections to Jollycade.
func TestArtFetchStopsWhenNotWanted(t *testing.T) {
	asked := make(chan struct{}, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-r.Context().Done() // a server that never answers
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	old := thumbBase
	thumbBase = srv.URL + "/"
	t.Cleanup(func() { thumbBase = old })
	a := &App{dir: t.TempDir()}
	g := &Game{Sys: "nes", Path: filepath.Join(a.dir, "roms", "Game (USA).nes"), Title: "Game"}
	p, _ := a.artCache(g)
	timed := func(what string, f func() string) {
		t.Helper()
		done := make(chan string, 1)
		go func() { done <- f() }()
		select {
		case got := <-done:
			if got != "" {
				t.Fatalf("%s: got a cover %q", what, got)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: still fetching 5 seconds after the tile went away", what)
		}
		if exists(p) || exists(p+".none") {
			t.Fatalf("%s: a fetch that was given up left a cover or marked it missing", what)
		}
	}
	// given up while the server is being asked
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-asked; cancel() }()
	timed("asking the server", func() string { return a.fetchArt(ctx, g) })
	// given up while waiting for a turn
	for i := 0; i < cap(artSem); i++ {
		artSem <- struct{}{}
	}
	t.Cleanup(func() {
		for len(artSem) > 0 {
			<-artSem
		}
	})
	ctx2, cancel2 := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel2()
	timed("waiting its turn", func() string { return a.fetchArt(ctx2, g) })
	select {
	case <-asked:
		t.Fatal("a fetch that never got its turn asked the server")
	default:
	}
}

// One screensaver or marquee download that stops arriving must not hold every other one behind it.
func TestGalleryDownloadGivesUpWhenNothingArrives(t *testing.T) {
	old := downloadIdle
	downloadIdle = 300 * time.Millisecond
	t.Cleanup(func() { downloadIdle = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl := w.(http.Flusher)
		switch r.URL.Path {
		case "/silent":
			w.Header().Set("Content-Length", "5000000")
			w.Write(append(append([]byte{}, png1...), make([]byte, 5000)...))
			fl.Flush()
			<-r.Context().Done()
		case "/mute":
			<-r.Context().Done()
		case "/slow": // longer than the limit in all, never quiet for that long
			w.Write(png1)
			for i := 0; i < 6; i++ {
				w.Write(make([]byte, 2000))
				fl.Flush()
				time.Sleep(120 * time.Millisecond)
			}
		}
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	dir := t.TempDir()
	for _, p := range []string{"/silent", "/mute"} {
		done := make(chan error, 1)
		go func() { done <- fetchMedia(srv.URL+p, filepath.Join(dir, "x.dl"), func(int64, int64) {}) }()
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), "nothing arrived") {
				t.Fatalf("%s: want a stalled-download error, got %v", p, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: the download is still waiting after 10 seconds", p)
		}
	}
	if err := fetchMedia(srv.URL+"/slow", filepath.Join(dir, "slow.dl"), func(int64, int64) {}); err != nil {
		t.Fatalf("a slow download that keeps arriving was given up: %v", err)
	}
}

// The list of a media folder is kept between requests. It must follow the folder.
func TestMediaListFollowsTheFolder(t *testing.T) {
	dir := t.TempDir()
	if n := len(mediaIn(dir)); n != 0 {
		t.Fatalf("an empty folder lists %d files", n)
	}
	pic := append(append([]byte{}, png1...), make([]byte, 64)...)
	os.WriteFile(filepath.Join(dir, "01"), pic, 0o644) // no extension, as Polycade stores them
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("not media"), 0o644)
	fs := mediaIn(dir)
	if len(fs) != 1 || fs[0].kind != "image" {
		t.Fatalf("want the one picture, got %v", fs)
	}
	fs[0].path = "scribbled on" // a caller's copy is its own
	if again := mediaIn(dir); len(again) != 1 || again[0].path != filepath.Join(dir, "01") {
		t.Fatalf("the kept list was changed through a caller's copy: %v", again)
	}
	os.WriteFile(filepath.Join(dir, "02.mp4"), []byte("\x00\x00\x00\x18ftypmp42 and then some video"), 0o644)
	if fs := mediaIn(dir); len(fs) != 2 || fs[1].kind != "video" {
		t.Fatalf("a file added later is not listed: %v", fs)
	}
	os.WriteFile(filepath.Join(dir, "01"), []byte("now this one is plain text, and longer than before"), 0o644)
	if fs := mediaIn(dir); len(fs) != 1 || fs[0].kind != "video" {
		t.Fatalf("a file replaced by something that is not media is still listed: %v", fs)
	}
	os.Remove(filepath.Join(dir, "02.mp4"))
	if fs := mediaIn(dir); len(fs) != 0 {
		t.Fatalf("a removed file is still listed: %v", fs)
	}
	if mediaIn(filepath.Join(dir, "not there")) != nil {
		t.Fatal("a missing folder lists files")
	}
}

// The pause menu is opened by the controller watcher and by the page, and its state is read by
// every request that describes the session. Run with -race: before 2.5.5 the flag was a plain
// bool written and read from all of them.
func TestPauseMenuFlagIsSafeToShare(t *testing.T) {
	a := &App{dir: t.TempDir(), byID: map[string]*Game{}, subs: map[chan string]bool{}}
	a.st.Plays, a.st.Fav = map[string]*PlayStat{}, map[string]bool{}
	os.MkdirAll(a.p("data"), 0o755)
	g := pcGame("steam", "220", "Half-Life 2", "steam://rungameid/220", a.dir)
	a.setGames(a.withPCList([]*Game{g}), nil)
	s := &Session{g: a.games[0], sys: systemByID["steam"], pc: true, started: time.Now(), done: make(chan struct{}), cancel: make(chan struct{})}
	a.seMu.Lock()
	a.sess = s
	a.seMu.Unlock()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			for n := 0; n < 50; n++ {
				a.sessionCmd("menu", 0)
			}
		}()
		go func() {
			defer wg.Done()
			for n := 0; n < 50; n++ {
				a.sessionCmd("resume", 0)
			}
		}()
		go func() {
			defer wg.Done()
			for n := 0; n < 50; n++ {
				a.boot()
				a.onPad("nav:up")
			}
		}()
	}
	wg.Wait()
	a.sessionCmd("resume", 0)
	if s.menuShown.Load() {
		t.Fatal("the menu is still marked open after Resume")
	}
	a.openMenu(s)
	a.openMenu(s) // a second open finds it open and leaves it
	if !s.menuShown.Load() || !a.boot()["session"].(map[string]any)["menu"].(bool) {
		t.Fatal("the menu is not reported open")
	}
	time.Sleep(400 * time.Millisecond) // let keepMenuInFront finish before the folder goes
}

// Re-reading the stores marks the best version of every game again. It must do that on copies:
// the games it starts from are the ones the menu is showing. Run with -race.
func TestStoreRefreshLeavesShownGamesAlone(t *testing.T) {
	a := bigLibrary(t, 2000)
	a.cfg.NoPC = true
	a.st.Art = true
	shown := a.games[0]
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				gamesAnswer(t, a, "q=mario&count=1")
			}
		}
	}()
	for i := 0; i < 10; i++ {
		a.refreshPC()
	}
	close(stop)
	wg.Wait()
	if !shown.PrimAll || !shown.PrimSys || len(a.games) != 2000 || a.games[0] == shown {
		t.Fatal("refreshPC changed the games being shown, or did not put copies in their place")
	}
	if gamesAnswer(t, a, "all=1&q=mario&count=1")["count"].(float64) == 0 {
		t.Fatal("search finds nothing after a store refresh")
	}
}

// Turning the marquee off in Settings reads which game the marquee shows. Run with -race.
func TestMarqueePrefIsSafeToShare(t *testing.T) {
	a := &App{dir: t.TempDir(), byID: map[string]*Game{}, subs: map[chan string]bool{}}
	a.st.Plays, a.st.Fav = map[string]*PlayStat{}, map[string]bool{}
	os.MkdirAll(a.p("data"), 0o755)
	mux := http.NewServeMux()
	a.routes(mux, "")
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 30; i++ {
			mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/pref?marquee=1", nil))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 30; i++ {
			a.showMarquee(fmt.Sprint(i))
		}
	}()
	wg.Wait()
}

func TestMaxPlayers(t *testing.T) {
	for s, want := range map[string]int{"": 0, "1": 1, "1-2": 2, "2 players": 2, "1 - 4": 4, "Up to 8": 8, "16": 16, "17": 0, "1-99": 1, "2, 4": 4, "0016": 16, "100": 0, "abc": 0, "4+": 4} {
		if got := maxPlayers(s); got != want {
			t.Errorf("maxPlayers(%q) = %d, want %d", s, got, want)
		}
	}
}

// An unpacked emulator is moved into place when it can be, and copied when the folder is already there.
func TestMoveTree(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "dl", "ra")
	writeTree(t, src, map[string]string{"retroarch.exe": "exe", "cores/a.dll": "core", "assets/x/y.png": "png"})
	dst := filepath.Join(root, "emulators", "retroarch-1.2.3")
	moveTree(src, dst)
	for _, f := range []string{"retroarch.exe", "cores/a.dll", "assets/x/y.png"} {
		if !exists(filepath.Join(dst, filepath.FromSlash(f))) {
			t.Fatalf("%s did not arrive", f)
		}
	}
	if exists(src) {
		t.Fatal("the folder was copied, not moved: a second copy is left behind")
	}
	// into a folder that is already there: copied over it, and what was there stays
	src2 := filepath.Join(root, "dl", "ra2")
	writeTree(t, src2, map[string]string{"retroarch.exe": "newer exe", "new.txt": "n"})
	writeTree(t, dst, map[string]string{"kept.cfg": "mine"})
	moveTree(src2, dst)
	if b, _ := os.ReadFile(filepath.Join(dst, "retroarch.exe")); string(b) != "newer exe" {
		t.Fatalf("the existing folder was not updated: %q", b)
	}
	for _, f := range []string{"kept.cfg", "new.txt", "cores/a.dll"} {
		if !exists(filepath.Join(dst, f)) {
			t.Fatalf("%s is missing after copying into an existing folder", f)
		}
	}
	if got := findFile(dst, "retroarch.exe", ""); got != filepath.Join(dst, "retroarch.exe") {
		t.Fatalf("findFile gave %q", got)
	}
}

// ---------- measurements: go test -run xxx -bench . -benchmem ----------

func benchGames(b *testing.B, query string) {
	a := bigLibrary(b, 60000)
	req := httptest.NewRequest("GET", "/api/games?"+query, nil)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		a.hGames(w, req)
		b.SetBytes(int64(w.Body.Len()))
	}
}

func BenchmarkGamesList60k(b *testing.B)    { benchGames(b, "all=1") }
func BenchmarkGamesSearch60k(b *testing.B)  { benchGames(b, "all=1&q=mar") }
func BenchmarkSearchCount60k(b *testing.B)  { benchGames(b, "all=1&q=a&count=1") }
func BenchmarkShrink(b *testing.B)          { benchShrink(b, shrink) }
func BenchmarkShrinkReference(b *testing.B) { benchShrink(b, shrinkReference) }

func benchShrink(b *testing.B, f func(image.Image, int, int) *image.RGBA) {
	img := noisePicture("rgba", 2000, 2000, 2)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f(img, 720, 720)
	}
}
