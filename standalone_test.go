package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// standaloneApp is an App whose library has one game for each standalone emulator.
func standaloneApp(t *testing.T) *App {
	t.Helper()
	a, _ := uiApp(t)
	roms := filepath.Join(filepath.Dir(a.dir), "roms")
	for _, f := range []string{"ps2/Ico (USA).bin", "ps2/Ico (USA).cue", "ps2/Okami (USA).chd", "ps3/Journey (USA).iso", "switch/Celeste (USA).nsp", "switch/notes.txt"} {
		p := filepath.Join(roms, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("rom"), 0o644)
	}
	a.cfg.RomRoots = []string{roms}
	games, unk := a.scanRoots([]string{roms}, nil)
	a.setGames(games, unk)
	a.st.Setup = true
	return a
}

func standIn(t *testing.T, p string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// The three systems are found in a ROM folder by their folder names, with the files each
// emulator can open. Other files in those folders are not games.
func TestStandaloneSystemsScan(t *testing.T) {
	a := standaloneApp(t)
	got := map[string]string{}
	for _, g := range a.games {
		got[g.Title] = g.Sys
	}
	want := map[string]string{"Ico": "ps2", "Okami": "ps2", "Journey": "ps3", "Celeste": "switch"}
	if len(got) != len(want) {
		t.Fatalf("games found: %v", got)
	}
	for title, sys := range want {
		if got[title] != sys {
			t.Errorf("%s is in %q, want %q", title, got[title], sys)
		}
	}
}

// What a game's page says before its emulator is there, and before the owner has added
// what the emulator needs from a real console: which program, and the folder to use.
func TestStandaloneNeeds(t *testing.T) {
	a := standaloneApp(t)
	problem := func(title string) string {
		w := httptest.NewRecorder()
		a.hGame(w, httptest.NewRequest("GET", "/api/game?id="+gameNamed(t, a, title).ID, nil))
		var d struct{ Problem string }
		json.Unmarshal(w.Body.Bytes(), &d)
		return d.Problem
	}
	for title, name := range map[string]string{"Ico": "PCSX2", "Journey": "RPCS3", "Celeste": "Eden"} {
		if p := problem(title); !strings.HasPrefix(p, name+" is not installed") || !strings.Contains(p, "Update Emulators") {
			t.Errorf("%s with no emulator: %q", title, p)
		}
		if err := a.launch(gameNamed(t, a, title).ID, "fresh"); err == nil {
			t.Fatalf("%s started with no emulator", title)
		}
	}
	for _, e := range standalones {
		standIn(t, a.standaloneExe(e))
	}
	pcsx2, rpcs3 := a.standaloneDir(standalones["pcsx2"]), a.standaloneDir(standalones["rpcs3"])
	if p := problem("Ico"); p != "PCSX2 needs a PS2 BIOS from your own console, in "+filepath.Join(pcsx2, "bios") {
		t.Errorf("PS2 with no BIOS: %q", p)
	}
	if p := problem("Journey"); p != "RPCS3 needs the PS3 system software file PS3UPDAT.PUP, from playstation.com, in "+rpcs3 {
		t.Errorf("PS3 with no system software: %q", p)
	}
	eden := filepath.Dir(a.standaloneExe(standalones["eden"]))
	if p := problem("Celeste"); p != "Eden needs the file prod.keys from your own Switch, in "+filepath.Join(eden, "user", "keys") {
		t.Errorf("Switch with no keys: %q", p)
	}
	if !exists(filepath.Join(eden, "user", "keys")) || !exists(filepath.Join(a.standaloneDir(standalones["pcsx2"]), "bios")) {
		t.Error("the folders the owner is sent to were not made")
	}
	if err := a.launch(gameNamed(t, a, "Ico").ID, "fresh"); err == nil || !strings.Contains(err.Error(), "PS2 BIOS") {
		t.Fatalf("a PS2 game started with no BIOS: %v", err)
	}
	// a dump's small companion files are not a BIOS; the 4 MB file is
	os.MkdirAll(filepath.Join(pcsx2, "bios"), 0o755)
	os.WriteFile(filepath.Join(pcsx2, "bios", "scph39001.nvm"), make([]byte, 1024), 0o644)
	if p := problem("Ico"); p == "" {
		t.Error("an .nvm file alone counted as a BIOS")
	}
	os.WriteFile(filepath.Join(pcsx2, "bios", "scph39001.bin"), make([]byte, 4<<20), 0o644)
	if p := problem("Ico"); p != "" {
		t.Errorf("PS2 with a BIOS: %q", p)
	}
	// the system software file waiting to be installed is enough for the page; installed is enough too
	os.WriteFile(filepath.Join(rpcs3, "PS3UPDAT.PUP"), []byte("pup"), 0o644)
	if p := problem("Journey"); p != "" {
		t.Errorf("PS3 with PS3UPDAT.PUP in place: %q", p)
	}
	// Settings lists the same needs for each system
	h := a.health()
	for _, row := range h["systems"].([]map[string]any) {
		if row["id"] == "ps2" && (row["ok"] != true || row["core"] != "PCSX2") {
			t.Errorf("Settings on PS2: %v", row)
		}
	}
}

// Each emulator is started on the game, full screen, to end when the game does, from its
// own folder. PCSX2's folder is made portable first and its first-run wizard switched off,
// without touching settings that are already there.
func TestStandaloneLaunch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in emulators are shell scripts")
	}
	a := standaloneApp(t)
	for _, e := range standalones {
		standIn(t, a.standaloneExe(e))
	}
	pcsx2, rpcs3 := a.standaloneDir(standalones["pcsx2"]), a.standaloneDir(standalones["rpcs3"])
	os.MkdirAll(filepath.Join(pcsx2, "bios"), 0o755)
	os.WriteFile(filepath.Join(pcsx2, "bios", "scph39001.bin"), make([]byte, 4<<20), 0o644)
	keys := filepath.Join(a.standaloneDir(standalones["eden"]), "user", "keys")
	os.MkdirAll(keys, 0o755)
	os.WriteFile(filepath.Join(keys, "prod.keys"), []byte("k"), 0o644)
	os.MkdirAll(filepath.Join(rpcs3, "dev_flash", "sys", "external"), 0o755)
	os.WriteFile(filepath.Join(rpcs3, "dev_flash", "sys", "external", "libfs.sprx"), []byte("x"), 0o644)
	run := func(title string) (args []string, dir string) {
		t.Helper()
		g := gameNamed(t, a, title)
		if err := a.launch(g.ID, "fresh"); err != nil {
			t.Fatal(err)
		}
		s := a.session()
		args, dir = append([]string(nil), s.cmd.Args[1:]...), s.cmd.Dir
		if s.info()["emu"] != systemByID[g.Sys].Emu {
			t.Errorf("%s: the session says %v", title, s.info()["emu"])
		}
		go a.exitGame()
		select {
		case <-s.done:
		case <-time.After(15 * time.Second):
			t.Fatalf("%s: Exit Game did not end it", title)
		}
		return
	}
	ico := gameNamed(t, a, "Ico")
	args, dir := run("Ico")
	if got := strings.Join(args, " "); got != "-batch -nogui -fullscreen -portable -- "+ico.Path || dir != pcsx2 {
		t.Errorf("PCSX2 started with %q in %q", got, dir)
	}
	ini := filepath.Join(pcsx2, "inis", "PCSX2.ini")
	if b := string(mustRead(t, ini)); !strings.Contains(b, "SetupWizardIncomplete = false") || !strings.Contains(b, "LUp = SDL-0/-LeftY") || !exists(filepath.Join(pcsx2, "portable.txt")) {
		t.Errorf("PCSX2's folder was not prepared: %q", b)
	}
	os.WriteFile(ini, []byte("[UI]\nMine = 1\nStartFullscreen = false\n\n[Pad1]\nCross = Keyboard/X\n\n[Other]\nKept = yes\n"), 0o644)
	run("Okami")
	b := string(mustRead(t, ini))
	for _, want := range []string{"Mine = 1\n", "StartFullscreen = true\n", "[Other]\nKept = yes\n", "EnablePINE = true\n", "[Pad1]\nType = DualShock2\n", "Cross = SDL-0/FaceSouth\nCross = SDL-2/FaceSouth\n", "[Pad2]\nType = DualShock2\n", "Cross = SDL-1/FaceSouth\nCross = SDL-3/FaceSouth\n"} {
		if !strings.Contains(b, want) {
			t.Errorf("PCSX2's settings lack %q:\n%s", want, b)
		}
	}
	if strings.Contains(b, "Keyboard/X") || strings.Count(b, "[Pad1]") != 1 {
		t.Errorf("the old bindings are still there:\n%s", b)
	}
	journey, celeste := gameNamed(t, a, "Journey"), gameNamed(t, a, "Celeste")
	if args, dir := run("Journey"); strings.Join(args, " ") != "--no-gui --fullscreen "+journey.Path || dir != rpcs3 {
		t.Errorf("RPCS3 started with %q in %q", args, dir)
	}
	if args, _ := run("Celeste"); strings.Join(args, " ") != "-f -g "+celeste.Path {
		t.Errorf("Eden started with %q", args)
	}
}

// The release files as each project names them (read from their release pages on
// Dec 27, 2026): the Windows build is taken, and nothing beside it.
func TestStandaloneAssets(t *testing.T) {
	for n, want := range map[string]bool{
		"pcsx2-v2.8.2-windows-x64-Qt.7z":              true,
		"pcsx2-v2.8.2-windows-x64-Qt-symbols.7z":      false,
		"pcsx2-v2.8.2-windows-x64-installer.exe":      false,
		"pcsx2-v2.8.2-linux-appimage-x64-Qt.AppImage": false,
		"pcsx2-v2.8.2-macos-Qt.tar.xz":                false,
	} {
		if pcsx2Asset(strings.ToLower(n)) != want {
			t.Errorf("PCSX2 %s: taken %v", n, !want)
		}
	}
	for n, want := range map[string]bool{
		"rpcs3-v0.0.44-20783-127867be_win64_msvc.7z":        true,
		"rpcs3-v0.0.44-20783-127867be_win64_msvc.7z.sha256": false,
	} {
		if rpcs3Asset(strings.ToLower(n)) != want {
			t.Errorf("RPCS3 %s: taken %v", n, !want)
		}
	}
}

// Eden is not on GitHub's release pages: its own server's list is read for the newest
// release's build for ordinary PCs, never a release candidate, and the zip is unpacked.
func TestInstallEden(t *testing.T) {
	a := standaloneApp(t)
	zipped := zipWith(t, map[string][]byte{"eden-cli.exe": fakeExe("filler"), "eden.exe": []byte("x")}) // big enough to pass the download size check
	asked := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/repos/eden-emu/eden/releases":
			json.NewEncoder(w).Encode([]ghRelease{
				release("v0.3.0-rc1", "Eden-Windows-v0.3.0-rc1-amd64-msvc-standard.zip"),
				release("v0.2.1", "Eden-Windows-v0.2.1-amd64-clang-pgo.zip", "Eden-Windows-v0.2.1-arm64-clang-standard.zip", "Eden-Windows-v0.2.1-amd64-msvc-standard.zip"),
				release("v0.2.0", "Eden-Windows-v0.2.0-amd64-msvc-standard.zip"),
			})
		default:
			if filepath.Base(r.URL.Path) != "Eden-Windows-v0.2.1-amd64-msvc-standard.zip" {
				http.NotFound(w, r)
				return
			}
			asked = r.URL.Path
			w.Write(zipped)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL) // GitHub's release lists are asked here too, and are not found
	oldT := http.DefaultClient.Transport
	http.DefaultClient.Transport = toServer{u}
	defer func() { http.DefaultClient.Transport = oldT }()
	if p := a.installStandalones(); len(p) != 2 { // PCSX2 and RPCS3 have no stand-in GitHub here
		t.Fatalf("problems: %v", p)
	}
	e := standalones["eden"]
	want := filepath.Join(a.standaloneDir(e), "eden-cli.exe")
	if asked == "" || a.standaloneExe(e) != want || !exists(want) {
		t.Fatalf("Eden: asked %q, program at %q, want %q", asked, a.standaloneExe(e), want)
	}
	// Update Emulators again: the release installed is still the newest, nothing is fetched
	asked = ""
	a.installStandalones()
	if asked != "" || a.cfg.EmulatorTags["eden"] != "v0.2.1" {
		t.Fatalf("Eden v0.2.1 was fetched again (%q), installed release noted as %q", asked, a.cfg.EmulatorTags["eden"])
	}
	// installed by an older Jollycade, which release unknown: it is replaced once
	delete(a.cfg.EmulatorTags, "eden")
	a.installStandalones()
	if asked == "" {
		t.Fatal("an Eden of unknown release was left as it was")
	}
}

// A PS3 package names its own game: the folder RPCS3 installs it into, and so the file
// Jollycade starts afterwards.
func TestPkgTitleID(t *testing.T) {
	dir := t.TempDir()
	h := make([]byte, 0x80)
	copy(h, "\x7fPKG")
	copy(h[0x30:], "UP0001-NPUB30000_00-0000000000000000")
	p := filepath.Join(dir, "Homebrew.pkg")
	os.WriteFile(p, h, 0o644)
	if id := pkgTitleID(p); id != "NPUB30000" {
		t.Errorf("title ID %q", id)
	}
	os.WriteFile(filepath.Join(dir, "x.pkg"), []byte("not a package at all, only a file with the name of one, long enough to read the header from......."), 0o644)
	if id := pkgTitleID(filepath.Join(dir, "x.pkg")); id != "" {
		t.Errorf("a file that is not a package gave %q", id)
	}
	g := &Game{Path: p}
	if args := rpcs3Args("R", g); args[2] != filepath.Join("R", "dev_hdd0", "game", "NPUB30000", "USRDIR", "EBOOT.BIN") {
		t.Errorf("a package starts %q", args)
	}
}

// Save State, Load State, and Resume for a PS2 game: PCSX2 is told over its command port
// to write and read its scratch slot, and the slots are Jollycade's own copies.
func TestPCSX2States(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in emulator is a shell script")
	}
	a := standaloneApp(t)
	e := standalones["pcsx2"]
	standIn(t, a.standaloneExe(e))
	dir := a.standaloneDir(e)
	os.MkdirAll(filepath.Join(dir, "bios"), 0o755)
	os.WriteFile(filepath.Join(dir, "bios", "scph39001.bin"), make([]byte, 4<<20), 0o644)
	scratch := filepath.Join(dir, "sstates", "SLUS-20000 (0DDFE767).09.p2s")
	saves, loaded := 0, []byte(nil)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	old := pineAddr
	pineAddr = ln.Addr().String()
	defer func() { pineAddr = old }()
	var mu sync.Mutex
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			msg := make([]byte, 6)
			io.ReadFull(c, msg)
			mu.Lock()
			switch {
			case msg[4] == 9 && msg[5] == 9: // answered first, written after, as PCSX2 does
				saves++
				n := saves
				go func() {
					time.Sleep(200 * time.Millisecond)
					os.MkdirAll(filepath.Dir(scratch), 0o755)
					os.WriteFile(scratch, zipWith(t, map[string][]byte{"Screenshot.png": []byte("png"), "eeMemory.bin": []byte(fmt.Sprint("state ", n))}), 0o644)
				}()
			case msg[4] == 0xA && msg[5] == 9:
				loaded, _ = os.ReadFile(scratch)
			}
			mu.Unlock()
			c.Write([]byte{5, 0, 0, 0, 0})
			c.Close()
		}
	}()
	g := gameNamed(t, a, "Ico")
	if err := a.launch(g.ID, "fresh"); err != nil {
		t.Fatal(err)
	}
	s := a.session()
	if s.info()["states"] != true {
		t.Fatal("the pause menu is not offered save states for a PS2 game")
	}
	if err := a.saveAlone(e, s, "2"); err != nil {
		t.Fatal(err)
	}
	slot := a.statePath(g, "2")
	kept := mustRead(t, slot)
	if string(mustRead(t, slot+".png")) != "png" {
		t.Error("the slot has no picture")
	}
	if err := a.saveAlone(e, s, "3"); err != nil { // PCSX2's scratch moves on
		t.Fatal(err)
	}
	if err := a.loadAlone(e, s, "2"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if !bytes.Equal(loaded, kept) {
		t.Error("PCSX2 was not handed slot 2 to load")
	}
	mu.Unlock()
	if st := a.listStates(g); len(st) != 2 {
		t.Errorf("states listed: %v", st)
	}
	a.exitGame()
	for end := time.Now().Add(5 * time.Second); a.session() != nil && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
	}
	if !exists(a.statePath(g, "auto")) {
		t.Fatal("Exit Game left nothing for Resume")
	}
	if err := a.launch(g.ID, ""); err != nil {
		t.Fatal(err)
	}
	args := strings.Join(a.session().cmd.Args[1:], " ")
	want := "-statefile " + filepath.Join(dir, "sstates", "jollycade-resume.p2s") + " -- " + g.Path
	if !strings.HasSuffix(args, want) {
		t.Errorf("Resume started PCSX2 with %q", args)
	}
	a.exitGame()
}

// One controller per player in RPCS3: a plugged-in gamepad comes before the panels.
func TestRPCS3Pads(t *testing.T) {
	y := rpcs3Pads([]int{0, 1, 2})
	for _, want := range []string{"Player 1 Input:\n  Handler: XInput\n  Device: \"XInput Pad #3\"\n", "Player 2 Input:\n  Handler: XInput\n  Device: \"XInput Pad #1\"\n", "Player 3 Input:\n  Handler: XInput\n  Device: \"XInput Pad #2\"\n", "    Cross: A\n", "    Left Stick Up: LS Y+\n"} {
		if !strings.Contains(y, want) {
			t.Errorf("lacks %q:\n%s", want, y)
		}
	}
	if y := rpcs3Pads(nil); !strings.Contains(y, "XInput Pad #1") || strings.Contains(y, "Player 2") {
		t.Errorf("with nothing connected:\n%s", y)
	}
}

// RPCS3 is taken out of exclusive full screen, in its own settings file or a new one.
func TestRPCS3Borderless(t *testing.T) {
	in := "Core:\n  PPU Decoder: Recompiler (LLVM)\nVideo:\n  Renderer: Vulkan\n  Exclusive Fullscreen Mode: Automatic\n  Frame limit: Auto\n"
	out := string(reRPCS3Exclusive.ReplaceAll([]byte(in), []byte("${1}Disable")))
	sh := "Video:\n  Shader Mode: Async Recompiler with Shader Interpreter\n  Shader Precision: Auto\n"
	if got := string(reRPCS3Shader.ReplaceAll([]byte(sh), []byte("${1}Async Recompiler (multi-threaded)"))); got != "Video:\n  Shader Mode: Async Recompiler (multi-threaded)\n  Shader Precision: Auto\n" {
		t.Errorf("shader mode:\n%s", got)
	}
	if out != strings.Replace(in, "Mode: Automatic", "Mode: Disable", 1) {
		t.Errorf("got:\n%s", out)
	}
}
