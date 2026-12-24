package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakePolycadeList lays out a ROM folder, Polycade's asset folder and a games.json
// shaped like the one Polycade AGS 2.23.2 writes, and points the user config dir at it.
func fakePolycadeList(t *testing.T) (roms string, assets string) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("AppData", base)                     // Windows
	t.Setenv("XDG_CONFIG_HOME", base)             // Linux
	t.Setenv("HOME", filepath.Join(base, "home")) // macOS falls back to ~/Library/Application Support
	roms = filepath.Join(base, "polycade", "games")
	assets = filepath.Join(base, "polycade", "assets")
	w := func(p, s string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w(filepath.Join(roms, "arcade", "1943.zip"), "rom")
	w(filepath.Join(roms, "arcade", "1942a.zip"), "rom")
	w(filepath.Join(roms, "snes", "ActRaiser (U) [!].zip"), "rom")
	w(filepath.Join(roms, "nes", "Contra (U).zip"), "rom")
	w(filepath.Join(roms, "nes", "Metroid (U).zip"), "rom")
	w(filepath.Join(assets, "arcade", "1943", "header-1.jpg"), "jpg")
	w(filepath.Join(assets, "arcade", "1943", "marquee-1.jpeg"), "jpg")
	w(filepath.Join(assets, "arcade", "1943", "trailerShort-1.mp4"), "mp4")
	w(filepath.Join(assets, "snes", "actraiser", "hero-1.png"), "png")
	w(filepath.Join(assets, "nes", "metroid", "header-1.jpg"), "jpg")
	w(filepath.Join(assets, "nes", "metroid", "logo-1.png"), "png")

	entry := func(rom, title string, images, videos map[string]string) map[string]any {
		return map[string]any{
			"scanPath": filepath.Join(roms, rom), "title": title, "type": "game",
			"longDescription": title + " long", "shortDescription": title + " short",
			"developer": "Capcom", "publisher": map[string]any{"name": "not a string"}, "releaseDate": "1987-01-01T00:00:00.000Z",
			"images": images, "videos": videos,
		}
	}
	doc := map[string]any{"gamesMetadata": map[string]any{
		"a": entry(filepath.Join("arcade", "1943.zip"), "1943 - The Battle of Midway",
			map[string]string{"header": filepath.Join(assets, "arcade", "1943", "header-1.jpg"), "marquee": filepath.Join(assets, "arcade", "1943", "marquee-1.jpeg")},
			map[string]string{"trailerShort": filepath.Join(assets, "arcade", "1943", "trailerShort-1.mp4")}),
		"b": entry(filepath.Join("snes", "ActRaiser (U) [!].zip"), "ActRaiser",
			map[string]string{"header": filepath.Join(assets, "snes", "actraiser", "header-missing.jpg"), "hero": filepath.Join(assets, "snes", "actraiser", "hero-1.png")}, nil),
		"c": entry(filepath.Join("nes", "Metroid (U).zip"), "Metroid",
			map[string]string{"header": filepath.Join(assets, "nes", "metroid", "header-1.jpg"), "logo": filepath.Join(assets, "nes", "metroid", "logo-1.png"), "marquee": filepath.Join(assets, "nes", "metroid", "marquee-missing.jpg")}, nil),
		"steam": map[string]any{"title": "Pinball FX", "steamID": "2328760"}, // no scanPath: ignored
	}}
	b, _ := json.Marshal(doc)
	gl, _ := os.UserConfigDir()
	w(filepath.Join(gl, "Polycade AGS", "games.json"), string(b))
	return roms, assets
}

func scanByFile(t *testing.T, a *App, roms string) map[string]*Game {
	t.Helper()
	games, _ := a.scanRoots([]string{roms}, nil)
	m := map[string]*Game{}
	for _, g := range games {
		m[filepath.Base(g.Path)] = g
	}
	return m
}

func TestPolycadeGameList(t *testing.T) {
	roms, assets := fakePolycadeList(t)
	a := &App{dir: t.TempDir()}
	got := scanByFile(t, a, roms)

	g := got["1943.zip"]
	if g == nil || g.Title != "1943 - The Battle of Midway" {
		t.Fatalf("arcade title should come from Polycade's list, got %+v", g)
	}
	if g.Image != filepath.Join(assets, "arcade", "1943", "header-1.jpg") || g.Marquee == "" || g.Video == "" {
		t.Fatalf("arcade art: image %q marquee %q video %q", g.Image, g.Marquee, g.Video)
	}
	if g.Desc != "1943 - The Battle of Midway long" || g.Dev != "Capcom" || g.Pub != "" || g.Year != 1987 {
		t.Fatalf("arcade facts: %q %q %q %d", g.Desc, g.Dev, g.Pub, g.Year)
	}

	s := got["ActRaiser (U) [!].zip"]
	if s.Title != "ActRaiser" || s.Tags != "(U) [!]" {
		t.Fatalf("console titles and tags stay from the file name: %q %q", s.Title, s.Tags)
	}
	if s.Image != filepath.Join(assets, "snes", "actraiser", "hero-1.png") {
		t.Fatalf("a missing header falls back to the hero picture, got %q", s.Image)
	}

	// no marquee art: the logo, else the tile picture
	if m := got["Metroid (U).zip"]; filepath.Base(m.Marquee) != "logo-1.png" || filepath.Base(m.Image) != "header-1.jpg" {
		t.Fatalf("a missing marquee falls back to the logo, got %q", m.Marquee)
	}
	if s.Marquee != s.Image {
		t.Fatalf("with no marquee and no logo, the tile picture is the marquee, got %q", s.Marquee)
	}

	if n := got["Contra (U).zip"]; n.Marquee != "" || n.Image != "" || n.Desc != "" {
		t.Fatalf("a ROM Polycade does not know is left alone: %+v", n)
	}
	if got["1942a.zip"].Title != "1942a" {
		t.Fatal("an arcade set Polycade does not know keeps its set name")
	}
}

func TestPolycadeGameListYieldsToGamelist(t *testing.T) {
	roms, _ := fakePolycadeList(t)
	os.MkdirAll(filepath.Join(roms, "arcade", "images"), 0o755)
	os.WriteFile(filepath.Join(roms, "arcade", "images", "1943-image.png"), []byte("png"), 0o644)
	os.WriteFile(filepath.Join(roms, "arcade", "gamelist.xml"), []byte(`<gameList><game><path>./1943.zip</path><name>1943: The Battle of Midway (US)</name><desc>mine</desc></game></gameList>`), 0o644)
	got := scanByFile(t, &App{dir: t.TempDir()}, roms)
	g := got["1943.zip"]
	if g.Title != "1943: The Battle of Midway" || g.Desc != "mine" || filepath.Base(g.Image) != "1943-image.png" {
		t.Fatalf("gamelist.xml and media folders win: %q %q %q", g.Title, g.Desc, g.Image)
	}
	if g.Marquee == "" {
		t.Fatal("what the gamelist lacks still comes from Polycade")
	}
}

func TestPolycadeGameListOff(t *testing.T) {
	roms, _ := fakePolycadeList(t)
	a := &App{dir: t.TempDir()}
	a.cfg.NoPolycadeList = true
	if g := scanByFile(t, a, roms)["1943.zip"]; g.Title != "1943" || g.Image != "" {
		t.Fatalf("skipPolycadeGameList: %q %q", g.Title, g.Image)
	}
}

// Art tools (and people) drop marquee-, header- and logo- pictures and MAME bezels
// straight into a game's asset folder without telling games.json. Polycade AGS
// shows them, so Jollycade fills the list's gaps from there too.
func TestPolycadeLooseArt(t *testing.T) {
	base := t.TempDir()
	t.Setenv("AppData", base)                     // Windows
	t.Setenv("XDG_CONFIG_HOME", base)             // Linux
	t.Setenv("HOME", filepath.Join(base, "home")) // macOS
	gl, _ := os.UserConfigDir()
	roms := filepath.Join(base, "games")
	assets := filepath.Join(gl, "polycade", "assets")
	put := func(p string, age time.Duration) string {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		os.Chtimes(p, at, at)
		return p
	}
	for _, r := range []string{"lastbld2", "wjammers", "magdrop2", "bad"} {
		put(filepath.Join(roms, "arcade", r+".zip"), 0)
	}
	lb := filepath.Join(assets, "arcade", "lastblade2")
	put(filepath.Join(lb, "marquee-The Last Blade 2.jpg"), 0)
	put(filepath.Join(lb, "header-The Last Blade 2.png"), 0)
	put(filepath.Join(lb, "logo-The Last Blade 2.png"), 0)
	put(filepath.Join(lb, "lastbld2.zip"), 0)
	put(filepath.Join(lb, "notes-1.txt"), 0)
	put(filepath.Join(lb, "330872", "marquee-official.png"), -time.Hour) // Polycade's own, in a numbered folder: not loose
	wj := filepath.Join(assets, "arcade", "windjammers")
	listedHeader := put(filepath.Join(wj, "header-f84a.png"), time.Hour)
	put(filepath.Join(wj, "header-mine.png"), 0) // newer, but the list names one that exists
	put(filepath.Join(wj, "marquee-old.jpeg"), time.Hour)
	put(filepath.Join(wj, "marquee-new.jpeg"), 0)
	md := filepath.Join(assets, "arcade", "magicaldropii")
	put(filepath.Join(md, "logo-Magical Drop II.png"), 0)
	put(filepath.Join(assets, "x", "marquee-escape.png"), 0)

	entry := func(rom, slug string, images map[string]string) map[string]any {
		return map[string]any{"scanPath": filepath.Join(roms, "arcade", rom+".zip"), "title": rom, "gameType": "arcade", "game": map[string]any{"slug": slug}, "images": images}
	}
	writeGameList(t, map[string]any{
		"1": entry("lastbld2", "lastblade2", map[string]string{}),
		"2": entry("wjammers", "windjammers", map[string]string{"header": listedHeader, "marquee": filepath.Join(wj, "marquee-gone.jpg")}),
		"3": entry("magdrop2", "magicaldropii", nil),
		"4": entry("bad", "../x", nil),
	})
	a := &App{dir: t.TempDir()}
	got := scanByFile(t, a, roms)
	t.Cleanup(func() { loadPolycadeMeta(true) })

	if g := got["lastbld2.zip"]; filepath.Base(g.Image) != "header-The Last Blade 2.png" || filepath.Base(g.Marquee) != "marquee-The Last Blade 2.jpg" {
		t.Errorf("art the list does not name: image %q marquee %q", g.Image, g.Marquee)
	}
	if d := a.mameBezelDir(&Game{Path: filepath.Join(roms, "arcade", "lastbld2.zip")}); d != lb {
		t.Errorf("a bezel in the game's folder: got %q, want %q", d, lb)
	}
	if g := got["wjammers.zip"]; g.Image != listedHeader || filepath.Base(g.Marquee) != "marquee-new.jpeg" {
		t.Errorf("the list wins where its file exists, a lost one gives way to the newest loose file: image %q marquee %q", g.Image, g.Marquee)
	}
	if g := got["magdrop2.zip"]; filepath.Base(g.Image) != "logo-Magical Drop II.png" || g.Marquee != g.Image {
		t.Errorf("only a loose logo: image %q marquee %q", g.Image, g.Marquee)
	}
	if g := got["bad.zip"]; g.Image != "" || g.Marquee != "" {
		t.Errorf("a slug that is not a folder name finds nothing: %q %q", g.Image, g.Marquee)
	}
}
