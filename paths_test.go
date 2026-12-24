package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestContainedPath(t *testing.T) {
	base := t.TempDir()
	root, outside := filepath.Join(base, "nes"), filepath.Join(base, "outside")
	os.MkdirAll(filepath.Join(root, "images"), 0o755)
	os.MkdirAll(outside, 0o755)
	inside := filepath.Join(root, "images", "game.png")
	secret := filepath.Join(outside, "secret.png")
	os.WriteFile(inside, png1, 0o644)
	os.WriteFile(secret, png1, 0o644)

	for _, tc := range []struct {
		p, want string
	}{
		{inside, inside},
		{filepath.Join(root, "images", "..", "images", "game.png"), inside}, // cleaned, still inside
		{filepath.Join(root, "..", "outside", "secret.png"), ""},
		{secret, ""},
		{filepath.Join(root, "images"), ""},             // a folder, not a picture
		{filepath.Join(root, "images", "none.png"), ""}, // missing
		{"", ""},
	} {
		if got := containedPath(root, tc.p); got != tc.want {
			t.Errorf("containedPath(%q) = %q, want %q", tc.p, got, tc.want)
		}
	}

	// a link the owner put inside the folder is followed (artwork kept on another drive)
	link := filepath.Join(root, "link.png")
	if err := os.Symlink(secret, link); err != nil {
		t.Logf("symlinks unavailable, skipping that part: %v", err)
	} else if got := containedPath(root, link); got != link {
		t.Errorf("a link inside the folder: got %q, want %q", got, link)
	}
}

// A gamelist.xml arrives with ROM packs, so its media paths must not be able to
// point the artwork server outside the system folder that was scanned.
func TestGamelistMediaStayInSystemFolder(t *testing.T) {
	base := t.TempDir()
	roms := filepath.Join(base, "roms", "nes")
	os.MkdirAll(filepath.Join(roms, "art"), 0o755)
	os.WriteFile(filepath.Join(base, "roms", "secret.png"), png1, 0o644)
	os.WriteFile(filepath.Join(roms, "art", "inside.png"), png1, 0o644)
	os.WriteFile(filepath.Join(roms, "Game.nes"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(roms, "gamelist.xml"), []byte(`<?xml version="1.0"?><gameList>
 <game><path>./Game.nes</path><image>./../secret.png</image><marquee>./art/inside.png</marquee></game>
</gameList>`), 0o644)
	gs := scanSystem(roms, systemByID["nes"])
	if len(gs) != 1 {
		t.Fatalf("games: %d", len(gs))
	}
	if gs[0].Image != "" {
		t.Errorf("gamelist image escaped the system folder: %q", gs[0].Image)
	}
	if want := filepath.Join(roms, "art", "inside.png"); gs[0].Marquee != want {
		t.Errorf("marquee inside the folder = %q, want %q", gs[0].Marquee, want)
	}
}

func TestValidSlot(t *testing.T) {
	for s, want := range map[string]bool{
		"auto": true, "1": true, "4": true, "9": true,
		"": false, "0": false, "10": false, "a": false, "../1": false, `\..\x`: false, "1 ": false,
	} {
		if validSlot(s) != want {
			t.Errorf("validSlot(%q) = %v, want %v", s, !want, want)
		}
	}
}

// The save-slot picture's slot name goes into a file path, so /img must not
// let a crafted slot walk out of the saves folder.
func TestStatePictureSlotChecked(t *testing.T) {
	g := &Game{ID: "g", Sys: "nes", Path: "/roms/nes/Game.zip"}
	a := &App{dir: t.TempDir(), byID: map[string]*Game{"g": g}}
	sd := a.stateDir(g)
	os.MkdirAll(sd, 0o755)
	os.WriteFile(a.statePath(g, "1")+".png", png1, 0o644)
	// what "/../../secret" lands on once "Game.slot" + slot + ".state.png" is resolved
	os.MkdirAll(filepath.Join(sd, "Game.slot"), 0o755)
	os.WriteFile(filepath.Join(sd, "..", "secret.state.png"), []byte("secret"), 0o644)

	get := func(slot string) int {
		rr := httptest.NewRecorder()
		a.hImg(rr, httptest.NewRequest(http.MethodGet, "/img?id=g&k=state&slot="+url.QueryEscape(slot), nil))
		return rr.Code
	}
	if c := get("1"); c != 200 {
		t.Fatalf("a real slot picture: got %d", c)
	}
	for _, slot := range []string{"/../../secret", `\..\..\secret`, "0", "10", ""} {
		if c := get(slot); c != 404 {
			t.Errorf("slot %q: got %d, want 404", slot, c)
		}
	}
}
