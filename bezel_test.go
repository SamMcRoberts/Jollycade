package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMameBezelDir(t *testing.T) {
	root, listed := t.TempDir(), t.TempDir()
	a := &App{dir: t.TempDir()}
	a.cfg.ImportFrom = filepath.Join(root, "emulators")
	put := func(p string) string {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	g := func(rom string) *Game { return &Game{Path: filepath.Join(root, "games", "arcade", rom+".zip")} }
	put(filepath.Join(root, "dkong.zip"))
	put(filepath.Join(root, "sf2.zip"))
	base := t.TempDir()
	t.Setenv("AppData", base)         // Windows
	t.Setenv("XDG_CONFIG_HOME", base) // Linux
	t.Setenv("HOME", base)            // macOS
	entry := func(rom, bezel string) any {
		return map[string]any{"scanPath": g(rom).Path, "images": map[string]string{"bezel": bezel}}
	}
	writeGameList(t, map[string]any{
		"1": entry("sf2", put(filepath.Join(listed, "sf2.zip"))),
		"2": entry("pacman", put(filepath.Join(listed, "other.zip"))), // MAME would not find this name
		"3": entry("dkong", filepath.Join(listed, "dkong.zip")),       // in the list, not downloaded
	})
	loadPolycadeMeta(false)
	t.Cleanup(func() { loadPolycadeMeta(true) })
	for rom, want := range map[string]string{"dkong": root, "sf2": listed, "pacman": "", "galaga": ""} {
		if got := a.mameBezelDir(g(rom)); got != want {
			t.Errorf("%s: got %q, want %q", rom, got, want)
		}
	}
	a.cfg.ImportFrom = ""
	if got := a.mameBezelDir(g("dkong")); got != "" {
		t.Errorf("no Polycade folder set: got %q", got)
	}
}

func writeGameList(t *testing.T, games map[string]any) {
	t.Helper()
	p := polycadeGameList()
	b, err := json.Marshal(map[string]any{"gamesMetadata": games})
	if err == nil {
		err = os.MkdirAll(filepath.Dir(p), 0o755)
	}
	if err == nil {
		err = os.WriteFile(p, b, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
}
