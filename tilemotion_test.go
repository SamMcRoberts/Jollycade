package main

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// twoFrames is a small animated GIF: red, then blue.
func twoFrames(t *testing.T, w, h int) string {
	t.Helper()
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}}
	g := &gif.GIF{Delay: []int{10, 10}}
	for i := range 2 {
		m := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		for p := range m.Pix {
			m.Pix[p] = uint8(i)
		}
		g.Image = append(g.Image, m)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestMovingPicture(t *testing.T) {
	d := t.TempDir()
	for name, c := range map[string]struct {
		body string
		want bool
	}{
		"gif under another name.jpeg": {twoFrames(t, 4, 2), true},
		"still.png":                   {string(png1), false},
		"animated.png":                {string(png1) + "\x00\x00\x00\x08acTL12345678crc.\x00\x00\x00\x01IDAT", true},
		"word in the picture.png":     {string(png1) + "\x00\x00\x00\x04IDATacTL", false},
		"still.webp":                  {"RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x10\x00\x00\x00", false},
		"animated.webp":               {"RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x12\x00\x00\x00", true},
		"empty.gif":                   {"", false},
	} {
		p := filepath.Join(d, name)
		os.WriteFile(p, []byte(c.body), 0o644)
		if got := movingPicture(p); got != c.want {
			t.Errorf("%s: moving %v, want %v", name, got, c.want)
		}
	}
	if movingPicture(filepath.Join(d, "missing.gif")) {
		t.Error("a missing file moves")
	}
}

func TestTileMotion(t *testing.T) {
	noPolycadeList(t)
	base := t.TempDir()
	roms, art := filepath.Join(base, "roms"), filepath.Join(base, "art")
	moving := twoFrames(t, 40, 20)
	writeTree(t, roms, map[string]string{
		"nes/Renamed.nes": "rom", "nes/Beside.nes": "rom", "nes/Video.nes": "rom", "nes/OnlyGif.nes": "rom",
		"nes/Clip.nes": "rom", "nes/videos/Clip.mp4": "mp4", "nes/Still.nes": "rom", "nes/Picked.nes": "rom",
	})
	writeTree(t, art, map[string]string{
		"nes/images/Renamed.jpeg": moving,
		"nes/images/Beside.png":   string(png1), "nes/images/Beside.gif": moving,
		"nes/images/Video.mp4":   "mp4",
		"nes/images/OnlyGif.gif": moving,
		"nes/images/Still.webp":  "RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x10\x00\x00\x00",
		"nes/images/Picked.gif":  moving,
	})
	a := &App{dir: filepath.Join(base, "Jollycade"), byID: map[string]*Game{}}
	a.cfg.ArtFolder = art
	writeTree(t, a.chosenRoot(), map[string]string{"nes/images/Picked.png": string(png1)})
	games, _ := a.scanRoots([]string{roms}, nil)
	a.setGames(games, nil)
	got := map[string]string{}
	by := map[string]*Game{}
	for _, g := range games {
		got[g.Title] = string(tileKind(g)) + " " + filepath.Base(g.Motion) + " " + filepath.Base(g.Image)
		by[g.Title] = g
	}
	for title, want := range map[string]string{
		"Renamed": "1 Renamed.jpeg Renamed.jpeg",
		"Beside":  "1 Beside.gif Beside.png",
		"Video":   "2 Video.mp4 .",
		"OnlyGif": "1 OnlyGif.gif OnlyGif.gif",
		"Clip":    "3 . .",
		"Still":   "0 . Still.webp",
		"Picked":  "0 . Picked.png", // the owner's own choice stays
	} {
		if got[title] != want {
			t.Errorf("%s: %q, want %q", title, got[title], want)
		}
	}

	thumbMu.Lock()
	thumbWarm[480] = true // no background pass over the library: it would still be writing while the test's folder is removed
	thumbMu.Unlock()

	// The tile's own picture is a still, however small the animated file is; the moving one is asked for by name.
	ask := func(q string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.hImg(w, httptest.NewRequest("GET", "/img?id="+by["Renamed"].ID+q, nil))
		return w
	}
	if b := ask("&w=480").Body.String(); b == "" || strings.HasPrefix(b, "GIF") {
		t.Fatal("the still tile got the animated file")
	}
	w := ask("&k=tile")
	if w.Body.String() != moving || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("moving art: %d bytes, cache %q", w.Body.Len(), w.Header().Get("Cache-Control"))
	}
}

// Moving Tiles in the menu: what plays, and that it stops for everything that covers the list.
func TestUIMovingTiles(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg to make a clip with")
	}
	b := openBrowser(t)
	a, url := uiApp(t)
	base := filepath.Dir(a.dir)
	roms, art := filepath.Join(base, "roms"), filepath.Join(base, "art")
	moving := twoFrames(t, 40, 20)
	writeTree(t, roms, map[string]string{"nes/Alpha.nes": "rom", "nes/Bravo.nes": "rom", "nes/Charlie.nes": "rom", "nes/Delta.nes": "rom", "nes/Echo.nes": "rom"})
	writeTree(t, art, map[string]string{"nes/images/Alpha.jpeg": moving, "nes/videos/keep": ""})
	for _, f := range []string{"images/Bravo", "videos/Charlie", "videos/Delta"} {
		out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc=s=64x48:d=1", "-c:v", "libvpx", filepath.Join(art, "nes", filepath.FromSlash(f)+".webm")).CombinedOutput()
		if err != nil {
			t.Skipf("ffmpeg could not make a clip: %s", out)
		}
	}
	a.cfg.RomRoots, a.cfg.ArtFolder = []string{roms}, art
	games, unk := a.scanRoots([]string{roms}, nil)
	a.setGames(games, unk)
	a.st.Setup = true
	b.open(url)
	b.until("the list", `S.rows.length === 5 && S.tiles.size === 5`)
	// which tiles have a moving picture on show, by first letter
	const playing = `[...S.tiles].filter(([, t]) => t.querySelector('.mv.on')).map(([i]) => S.rows[i][1][0]).sort().join('')`
	is := func(what, want string) {
		t.Helper()
		b.until(what+": "+want, `(`+playing+`) === `+jsString(want))
	}
	b.eval(`S.zone = 'grid'; S.sel = 0; applyFocus()`)
	b.until("a quiet list", `S.rowH > 0`)
	if b.eval(`new Promise(r => setTimeout(r, 900)).then(() => document.querySelectorAll('.mv').length)`) != 0.0 {
		t.Fatal("tiles move with the setting off")
	}

	set := func(choice string) {
		b.eval(`goView('settings')`)
		b.eval(`[...document.querySelectorAll('#settings .set-tab')].find(x => x.textContent === 'Games').click()`)
		b.press("Moving Tiles")
		b.untilDialog("Moving Tiles")
		b.press(choice)
		b.until("the choice to be saved", `!S.stack.length`)
		b.eval(`goView('all')`)
		b.until("the list again", `S.view === 'all' && S.tiles.size === 5`)
		b.eval(`S.zone = 'grid'; S.sel = 0; applyFocus()`)
	}
	set("Highlighted Game")
	is("the highlighted game's picture", "A")
	b.key("ArrowRight")
	is("its video", "B")
	b.key("ArrowRight")
	is("a preview clip", "C")
	b.eval(`S.sel = 4; applyFocus()`)
	is("a game with nothing that moves", "")

	set("Every Game")
	is("all moving art, no preview clips", "AB")
	b.eval(`S.sel = 3; applyFocus()`)
	is("and the clip of the highlighted game", "ABD")
	b.eval(`openDetail(S.rows[3][0])`)
	is("a game's page over the list", "")
	b.until("the page to be open", `S.stack.length === 1`)
	b.eval(`popOverlay()`)
	is("back on the list", "ABD")
	b.eval(`S.zone = 'side'; applyFocus()`)
	is("from the side menu", "AB")
	b.eval(`goView('settings')`)
	is("in Settings", "")
	b.clean()
}
