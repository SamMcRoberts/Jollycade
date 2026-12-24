package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Two regional subfolders with their own media folders and a ROM of the same
// name each: each ROM gets the art beside it, not whichever folder was walked
// first. A ROM with no media of its own still falls back to the system folder.
func TestMediaPrefersFolderBesideROM(t *testing.T) {
	roms := filepath.Join(t.TempDir(), "n64")
	for _, f := range []string{
		"Europe/Tetris.z64", "Europe/images/Tetris.png", "Europe/videos/Tetris.mp4",
		"USA/Tetris.z64", "USA/images/Tetris.png", "USA/videos/Tetris.mp4",
		"Japan/Tetris.z64", "images/Tetris-marquee.png",
	} {
		p := filepath.Join(roms, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, png1, 0o644)
	}
	gs := scanSystem(roms, systemByID["n64"])
	if len(gs) != 3 {
		t.Fatalf("games: %d", len(gs))
	}
	for _, g := range gs {
		dir := filepath.Dir(g.Path)
		if g.Marquee != filepath.Join(roms, "images", "Tetris-marquee.png") {
			t.Fatalf("%s: marquee %q, want the system folder's", g.Path, g.Marquee)
		}
		if filepath.Base(dir) == "Japan" {
			if g.Image == "" || g.Video == "" {
				t.Fatalf("%s: a ROM without its own media should still fall back to a match elsewhere", g.Path)
			}
			continue
		}
		if want := filepath.Join(dir, "images", "Tetris.png"); g.Image != want {
			t.Fatalf("%s: image %q, want %q", g.Path, g.Image, want)
		}
		if want := filepath.Join(dir, "videos", "Tetris.mp4"); g.Video != want {
			t.Fatalf("%s: video %q, want %q", g.Path, g.Video, want)
		}
	}
}
