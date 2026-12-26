package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// fakeArtcade answers like the Artcade bucket: a listing two keys a page, and the files.
func fakeArtcade(t *testing.T, files map[string][]byte) *int {
	t.Helper()
	lists := 0
	var keys []string
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			lists++
			prefix, marker := r.URL.Query().Get("prefix"), r.URL.Query().Get("marker")
			type obj struct{ Key string }
			res := struct {
				XMLName     xml.Name `xml:"ListBucketResult"`
				IsTruncated bool
				Contents    []obj
			}{}
			for _, k := range keys {
				if strings.HasPrefix(k, prefix) && k > marker {
					if len(res.Contents) == 2 {
						res.IsTruncated = true
						break
					}
					res.Contents = append(res.Contents, obj{k})
				}
			}
			xml.NewEncoder(w).Encode(res)
			return
		}
		b, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			w.WriteHeader(404)
			return
		}
		if string(b) == "status 500" { // the server failing, not the file
			w.WriteHeader(500)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	base, gap := artcadeBase, artcadeGap
	artcadeBase, artcadeGap = srv.URL, 0
	t.Cleanup(func() { artcadeBase, artcadeGap = base, gap })
	return &lists
}

func zipOf(t *testing.T, name string) []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	f, _ := zw.Create(name)
	f.Write([]byte("<mamelayout/>"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestArtcadeFillsGaps(t *testing.T) {
	lists := fakeArtcade(t, map[string][]byte{
		// Windjammers: two exact marquees; the one that fills more width wins
		"Marquees/Static/arcade2/marquee-wjammers.jpg":          pngOf(400, 300, color.RGBA{0, 0, 255, 255}),
		"Community-Marquees/Static/arcade/marquee-wjammers.png": pngOf(1920, 360, color.RGBA{255, 0, 0, 255}),
		"Marquees/Static/arcade2/marquee-wjammersa.jpg":         pngOf(1920, 360, color.White), // another set: never taken
		"Headers/Static/arcade/header-Windjammers.png":          pngOf(460, 215, color.White),  // by title
		"Bezels/arcade1/wjammers.zip":                           zipOf(t, "default.lay"),
		"Bezels/arcade1/":                                       nil, // the folder itself
		// a console game goes by its title, in its own folder
		"Headers/Static/snes/header-Super Punch-Out!!.png": pngOf(460, 215, color.White),
		"Headers/Static/nes/header-Super Punch-Out!!.png":  pngOf(460, 215, color.Black), // another system: never taken
	})
	a := &App{dir: t.TempDir()}
	wj := &Game{Sys: "mame", Path: filepath.Join("C:", "games", "arcade", "wjammers.zip"), Title: "Windjammers"}
	spo := &Game{Sys: "snes", Path: filepath.Join("C:", "games", "snes", "Super Punch-Out!! (USA).sfc"), Title: "Super Punch-Out!!"}
	none := &Game{Sys: "mame", Path: filepath.Join("C:", "games", "arcade", "nosuch.zip"), Title: "No Such Game"}
	games := []*Game{wj, spo, none}

	c := &artcadeClient{}
	ix, err := c.load(games, map[string]bool{"marquees": true, "images": true, "bezels": true})
	if err != nil {
		t.Fatal(err)
	}
	if *lists < 10 {
		t.Fatalf("listed %d pages: the folders the games need, official and community, page by page", *lists)
	}

	if !a.needsBezel(wj) || a.needsBezel(spo) {
		t.Fatal("bezels: only games MAME runs, and only without one")
	}
	m, i, b := a.artcadeFor(c, ix, wj, true, true, true)
	if !m || !i || !b {
		t.Fatalf("Windjammers: marquee %v picture %v bezel %v", m, i, b)
	}
	f, err := os.Open(filepath.Join(a.foundRoot(), "arcade", "marquees", "wjammers.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	mq, _, err := image.Decode(f)
	f.Close()
	if err != nil || mq.Bounds().Dx() != marqueeW || mq.Bounds().Dy() != marqueeH {
		t.Fatalf("marquee: %v %v", err, mq.Bounds())
	}
	if r, g, bl, _ := mq.At(10, 180).RGBA(); r < 0xc000 || g > 0x4000 || bl > 0x4000 {
		t.Fatal("the marquee that fills the width should win over the letterboxed one")
	}
	if !exists(filepath.Join(a.foundRoot(), "arcade", "images", "wjammers.png")) {
		t.Fatal("tile picture found by title not saved")
	}
	if a.needsBezel(wj) || a.mameBezelDir(wj) != filepath.Join(a.foundRoot(), "arcade", "bezels") {
		t.Fatalf("the found bezel should be what MAME is pointed at: %q", a.mameBezelDir(wj))
	}

	if m, i, _ := a.artcadeFor(c, ix, spo, true, true, false); m || !i {
		t.Fatalf("Super Punch-Out!!: marquee %v picture %v", m, i)
	}
	if b, _ := os.ReadFile(filepath.Join(a.foundRoot(), "snes", "images", "Super Punch-Out!! (USA).png")); !bytes.Equal(b, pngOf(460, 215, color.White)) {
		t.Fatal("the SNES picture, not the NES one, should be saved as it came")
	}

	if m, i, b := a.artcadeFor(c, ix, none, true, true, true); m || i || b {
		t.Fatal("a game Artcade does not have gets nothing")
	}
	if m, _, _ := a.artcadeFor(c, ix, wj, true, false, false); m {
		t.Fatal("a marquee already found is not fetched again")
	}
}

// Artcade notes a game once it has given what it has, so the next run does not ask again;
// a fetch that failed leaves no note, so the next run does.
func TestArtcadeNotesWhatItAsked(t *testing.T) {
	files := map[string][]byte{
		"Marquees/Static/arcade/marquee-flaky.png":  []byte("status 500"),
		"Marquees/Static/arcade/marquee-broken.png": []byte("not a picture"),
		"Marquees/Static/arcade/marquee-noted.png":  pngOf(1920, 360, color.White),
	}
	fakeArtcade(t, files)
	a := &App{dir: t.TempDir()}
	game := func(set string) *Game {
		return &Game{Sys: "mame", Path: filepath.Join("C:", "games", "arcade", set+".zip"), Title: set}
	}
	flaky, broken, noted, none := game("flaky"), game("broken"), game("noted"), game("nosuch")
	c := &artcadeClient{}
	ix, err := c.load([]*Game{flaky, broken, noted, none}, map[string]bool{"marquees": true})
	if err != nil {
		t.Fatal(err)
	}
	note := func(g *Game) bool { sys, name := artPlace(g); return missedRecently(a.missFile(sys, name, "artcade")) }

	for _, g := range []*Game{broken, none} {
		if m, _, _ := a.artcadeFor(c, ix, g, true, false, false); m || !note(g) {
			t.Errorf("%s: Artcade has nothing usable: noted %v", g.Title, note(g))
		}
	}
	if m, _, _ := a.artcadeFor(c, ix, flaky, true, false, false); m || note(flaky) {
		t.Fatalf("a fetch that failed is not noted: got %v, noted %v", m, note(flaky))
	}
	files["Marquees/Static/arcade/marquee-flaky.png"] = pngOf(1920, 360, color.White)
	if m, _, _ := a.artcadeFor(c, ix, flaky, true, false, false); !m || !note(flaky) {
		t.Fatalf("asked again, it is fetched: got %v, noted %v", m, note(flaky))
	}

	sys, name := artPlace(noted)
	os.MkdirAll(a.missDir(sys), 0o755)
	os.WriteFile(a.missFile(sys, name, "artcade")+".none", nil, 0o644)
	if m, _, _ := a.artcadeFor(c, ix, noted, true, false, false); m {
		t.Fatal("a game asked about lately is not asked again")
	}
}

func TestArtcadeSwitch(t *testing.T) {
	a := &App{dir: t.TempDir()}
	a.games = []*Game{{Sys: "mame", Path: filepath.Join("C:", "games", "arcade", "wjammers.zip"), Title: "Windjammers", Marquee: "m.png", Image: "i.png"}}
	if _, _, b, _ := a.artWants(); b != 0 {
		t.Fatal("bezels are only wanted with Artcade on")
	}
	a.st.Artcade = true
	if _, _, b, games := a.artWants(); b != 1 || len(games) != 1 {
		t.Fatalf("with Artcade on, the game without a bezel is wanted: %d %d", b, len(games))
	}
}

// ---------- added when #36 was merged ----------

// A bezel is handed to MAME as it comes, so only a plain one is kept: a zip with a layout
// in it, of modest size, and with no script in the layout.
func TestCheckBezelZip(t *testing.T) {
	mk := func(files map[string]string) []byte {
		var b bytes.Buffer
		zw := zip.NewWriter(&b)
		for name, body := range files {
			f, _ := zw.Create(name)
			f.Write([]byte(body))
		}
		zw.Close()
		return b.Bytes()
	}
	if err := checkBezelZip(mk(map[string]string{"Bezel.png": "png", "Default.lay": `<mamelayout version="2"><view name="Bezel"/></mamelayout>`})); err != nil {
		t.Fatalf("a plain bezel: %v", err)
	}
	many := map[string]string{"default.lay": "<mamelayout/>"}
	for i := 0; i < 220; i++ {
		many[fmt.Sprintf("p%d.png", i)] = "x"
	}
	for name, b := range map[string][]byte{
		"not a zip":    []byte("hello"),
		"no layout":    mk(map[string]string{"Bezel.png": "png"}),
		"a script":     mk(map[string]string{"Bezel.png": "png", "DEFAULT.LAY": "<mamelayout><SCRIPT>os.exit()</SCRIPT></mamelayout>"}),
		"a big layout": mk(map[string]string{"default.lay": strings.Repeat(" ", 3<<20)}),
		"many files":   mk(many),
	} {
		if err := checkBezelZip(b); !errors.Is(err, errArtcadeFile) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Stop works while the Artcade list is still being read, which takes a few hundred
// requests with a big library: nothing is looked up and it says it was stopped.
func TestFindMissingArtStopsWhileReadingArtcade(t *testing.T) {
	lists := fakeArtcade(t, map[string][]byte{})
	a, _ := findLibrary(t, 20)
	a.st.Artcade = true
	a.findStop.Store(false)
	c := &artcadeClient{stop: func() bool { return *lists >= 3 }}
	if _, err := c.load(a.games, map[string]bool{"marquees": true, "images": true, "bezels": true}); !errors.Is(err, errArtcadeStopped) {
		t.Fatalf("load after Stop: %v", err)
	}
	if *lists != 3 {
		t.Fatalf("%d list requests were made, 3 before Stop", *lists)
	}
}
