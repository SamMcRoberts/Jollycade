package main

import (
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for f, s := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// libraryDump is every game the scan gave, field by field, in a fixed order.
func libraryDump(games []*Game) string {
	var lines []string
	for _, g := range games {
		lines = append(lines, fmt.Sprintf("%+v", *g))
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func noPolycadeList(t *testing.T) {
	base := t.TempDir()
	t.Setenv("AppData", base)
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("HOME", filepath.Join(base, "home"))
}

func TestScanReusesUnchangedFolders(t *testing.T) {
	noPolycadeList(t)
	roms := filepath.Join(t.TempDir(), "roms")
	writeTree(t, roms, map[string]string{
		"nes/Contra (USA).nes":            "rom",
		"nes/Metroid (USA).nes":           "rom",
		"nes/images/Contra (USA).png":     "png",
		"snes/ActRaiser (USA).sfc":        "rom",
		"snes/gamelist.xml":               `<gameList><game><path>./ActRaiser (USA).sfc</path><name>ActRaiser</name><desc>one</desc><image>./media/deep/box/ActRaiser.png</image></game></gameList>`,
		"n64/USA/Tetris (USA).z64":        "rom",
		"n64/USA/images/Tetris (USA).png": "png",
	})
	a := &App{dir: t.TempDir()}
	scan := func(wantReused int) map[string]*Game {
		t.Helper()
		games, _ := a.scanRoots([]string{roms}, nil)
		if a.scanReused != wantReused {
			t.Fatalf("reused %d folders, want %d", a.scanReused, wantReused)
		}
		fresh, _ := (&App{dir: t.TempDir()}).scanRoots([]string{roms}, nil)
		if got, want := libraryDump(games), libraryDump(fresh); got != want {
			t.Fatalf("library differs from a full scan:\n%s\nwant\n%s", got, want)
		}
		m := map[string]*Game{}
		for _, g := range games {
			m[filepath.Base(g.Path)] = g
		}
		return m
	}
	scan(0)
	first := scan(3)
	// Windows keeps times to 100ns, but other file systems are coarser: make sure a
	// change lands on a different time than the first scan saw.
	time.Sleep(20 * time.Millisecond)

	writeTree(t, roms, map[string]string{"nes/Zelda (USA).nes": "rom"})
	if scan(2)["Zelda (USA).nes"] == nil {
		t.Fatal("new ROM missing")
	}
	writeTree(t, roms, map[string]string{"nes/images/Metroid (USA).png": "png"})
	if scan(2)["Metroid (USA).nes"].Image == "" {
		t.Fatal("new picture missing")
	}
	writeTree(t, roms, map[string]string{"nes/Metroid (USA).nes": "a longer rom"})
	if scan(2)["Metroid (USA).nes"].Size != int64(len("a longer rom")) {
		t.Fatal("size of a replaced ROM is stale")
	}
	os.Remove(filepath.Join(roms, "nes", "Zelda (USA).nes"))
	if scan(2)["Zelda (USA).nes"] != nil {
		t.Fatal("removed ROM still listed")
	}
	writeTree(t, roms, map[string]string{"snes/gamelist.xml": `<gameList><game><path>./ActRaiser (USA).sfc</path><name>ActRaiser</name><desc>two</desc><image>./media/deep/box/ActRaiser.png</image></game></gameList>`})
	if scan(2)["ActRaiser (USA).sfc"].Desc != "two" {
		t.Fatal("edited gamelist.xml not read")
	}
	// art the gamelist names, deeper than the media walk goes, turning up later
	writeTree(t, roms, map[string]string{"snes/media/deep/box/ActRaiser.png": "png"})
	if scan(2)["ActRaiser (USA).sfc"].Image == "" {
		t.Fatal("gamelist art that appeared later is missing")
	}
	writeTree(t, roms, map[string]string{"n64/USA/Wave Race (USA).z64": "rom"})
	if scan(2)["Wave Race (USA).z64"] == nil {
		t.Fatal("ROM added in a regional subfolder missing")
	}
	// a folder mapped to another system is scanned as that system
	a.cfg.FolderMap = map[string]string{strings.ToLower(filepath.Join(roms, "nes")): "nesh"}
	games, _ := a.scanRoots([]string{roms}, nil)
	for _, g := range games {
		if strings.Contains(g.Path, string(os.PathSeparator)+"nes"+string(os.PathSeparator)) && g.Sys != "nesh" {
			t.Fatalf("%s still %s after remapping its folder", g.Path, g.Sys)
		}
	}
	if a.scanReused != 2 {
		t.Fatalf("reused %d after remapping one folder", a.scanReused)
	}
	if first["Contra (USA).nes"].Sys != "nes" {
		t.Fatal("a later scan changed a game from an earlier one")
	}
}

// Primaries are worked out again over reused and rescanned folders together,
// without touching the games an earlier scan handed out.
func TestScanReuseKeepsPrimariesRight(t *testing.T) {
	noPolycadeList(t)
	roms := filepath.Join(t.TempDir(), "roms")
	writeTree(t, roms, map[string]string{"mame/sf2.zip": "rom", "fbneo/readme.txt": "x"})
	a := &App{dir: t.TempDir()}
	games, _ := a.scanRoots([]string{roms}, nil)
	if len(games) != 1 || !games[0].PrimAll {
		t.Fatalf("first scan: %+v", games)
	}
	old := games[0]
	time.Sleep(20 * time.Millisecond)
	writeTree(t, roms, map[string]string{"fbneo/sf2.zip": "rom"}) // FinalBurn Neo ranks above MAME
	games, _ = a.scanRoots([]string{roms}, nil)
	if a.scanReused != 1 || len(games) != 2 {
		t.Fatalf("reused %d, games %d", a.scanReused, len(games))
	}
	for _, g := range games {
		if g.PrimAll != (g.Sys == "fbneo") || !g.PrimSys {
			t.Fatalf("%s: primSys %v primAll %v", g.Sys, g.PrimSys, g.PrimAll)
		}
	}
	if !old.PrimAll {
		t.Fatal("the reused folder's earlier game was changed in place")
	}
}

func TestScanReuseFollowsPolycadeList(t *testing.T) {
	roms, _ := fakePolycadeList(t)
	a := &App{dir: t.TempDir()}
	scanByFile(t, a, roms)
	if g := scanByFile(t, a, roms)["1943.zip"]; a.scanReused != 3 || g.Title != "1943 - The Battle of Midway" {
		t.Fatalf("reused %d, title %q", a.scanReused, g.Title)
	}
	a.cfg.NoPolycadeList = true
	if g := scanByFile(t, a, roms)["1943.zip"]; a.scanReused != 0 || g.Title != "1943" {
		t.Fatalf("list off: reused %d, title %q", a.scanReused, g.Title)
	}
	a.cfg.NoPolycadeList = false
	scanByFile(t, a, roms)
	gl, _ := os.UserConfigDir()
	p := filepath.Join(gl, "Polycade AGS", "games.json")
	b, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(b), "1943 - The Battle of Midway", "1943: Midway", -1)), 0o644)
	if g := scanByFile(t, a, roms)["1943.zip"]; a.scanReused != 0 || g.Title != "1943: Midway" {
		t.Fatalf("list edited: reused %d, title %q", a.scanReused, g.Title)
	}
}

func TestScanCacheAcrossRestart(t *testing.T) {
	noPolycadeList(t)
	roms := filepath.Join(t.TempDir(), "roms")
	writeTree(t, roms, map[string]string{"nes/Contra (USA).nes": "rom", "nes/images/Contra (USA).png": "png", "snes/ActRaiser (USA).sfc": "rom"})
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "data"), 0o755)
	a := &App{dir: dir}
	games, unk := a.scanRoots([]string{roms}, nil)
	a.setGames(games, unk)
	a.saveCache()

	b := &App{dir: dir}
	b.loadCache()
	again, _ := b.scanRoots([]string{roms}, nil)
	if b.scanReused != 2 {
		t.Fatalf("after a restart reused %d folders", b.scanReused)
	}
	if libraryDump(again) != libraryDump(games) {
		t.Fatalf("library from the cache differs:\n%s\nwant\n%s", libraryDump(again), libraryDump(games))
	}

	// a cache written by another version is shown at start but never reused
	p := filepath.Join(dir, "data", "library.gob")
	f, _ := os.Open(p)
	var c cacheFile
	gob.NewDecoder(f).Decode(&c)
	f.Close()
	c.Version = 0
	f, _ = os.Create(p)
	gob.NewEncoder(f).Encode(&c)
	f.Close()
	o := &App{dir: dir}
	o.loadCache()
	if len(o.games) != 2 || len(o.scanFolders) != 0 {
		t.Fatalf("old cache: %d games, %d folders", len(o.games), len(o.scanFolders))
	}
	o.scanRoots([]string{roms}, nil)
	if o.scanReused != 0 {
		t.Fatalf("old cache reused %d folders", o.scanReused)
	}
}
