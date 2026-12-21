package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func v2App(t *testing.T) *App {
	a := &App{dir: t.TempDir(), subs: map[chan string]bool{}, byID: map[string]*Game{}}
	a.st.Plays, a.st.Fav = map[string]*PlayStat{}, map[string]bool{}
	os.MkdirAll(a.p("data"), 0o755)
	add := func(id, sys, title, genre, players string) {
		g := &Game{ID: id, Sys: sys, Title: title, Genre: genre, Players: players, PrimAll: true, PrimSys: true, Path: filepath.Join(a.dir, "roms", sys, title+".rom")}
		a.games = append(a.games, g)
		a.byID[id] = g
	}
	for i, t := range []string{"A", "B", "C", "D", "E", "F"} {
		g := "Platform / Run & Jump"
		if i == 5 {
			g = "platform"
		}
		add("n"+t, "nes", t, g, []string{"1", "1-2", "2", "4", "1", ""}[i])
	}
	add("s1", "snes", "Z", "Shooter", "1")
	return a
}

func TestHideCollectionsAndStats(t *testing.T) {
	a := v2App(t)
	cols := a.collections()
	got := map[string]int{}
	for _, c := range cols {
		got[c.ID] = c.Count
	}
	if got["random"] != 7 || got["2p"] != 3 || got["4p"] != 1 || got["genre:Platform"] != 6 {
		t.Fatalf("collections: %v", got)
	}
	if _, ok := got["genre:Shooter"]; ok {
		t.Fatal("a genre with one game is not worth a tile")
	}
	if _, ok := got["beaten"]; ok {
		t.Fatal("no beaten tile before anything is beaten")
	}
	a.st.Beaten = map[string]bool{"nA": true}
	a.st.HideGame = map[string]bool{"nB": true}
	got = map[string]int{}
	for _, c := range a.collections() {
		got[c.ID] = c.Count
	}
	if got["beaten"] != 1 || got["2p"] != 2 || got["random"] != 6 {
		t.Fatalf("after hide and beaten: %v", got)
	}
	a.st.HideSys = map[string]bool{"nes": true}
	if b := a.boot(); b["total"].(int) != 1 || len(b["systems"].([]map[string]any)) != 1 {
		t.Fatalf("a hidden system must leave the counts: %v %v", b["total"], b["systems"])
	}
	if run := a.attractRun(10); len(run) != 1 {
		t.Fatalf("attract mode must skip hidden games, got %d", len(run))
	}
	a.addPlaytime("nA", 2*time.Second) // too short to count
	a.addPlaytime("nA", 90*time.Second)
	a.addPlaytime("nA", 30*time.Second)
	if a.st.Plays["nA"].Secs != 120 {
		t.Fatalf("play time: %d", a.st.Plays["nA"].Secs)
	}
	if maxPlayers("1-4") != 4 || maxPlayers("2 players") != 2 || maxPlayers("") != 0 || mainGenre("Action-Adventure / RPG") != "Action-Adventure" {
		t.Fatal("parsing")
	}
}

func TestLock(t *testing.T) {
	a := v2App(t)
	if a.locked() || validCode("udl") || validCode("udlx") || !validCode("uudd") {
		t.Fatal("codes")
	}
	a.st.Lock = "udlr"
	if !a.locked() {
		t.Fatal("a code is set and nothing was entered: locked")
	}
	a.unlockUntil = time.Now().Add(time.Minute)
	if a.locked() {
		t.Fatal("unlocked for a while after the code")
	}
	a.unlockUntil = time.Now().Add(-time.Second)
	if !a.locked() {
		t.Fatal("locks itself again")
	}
}

func TestControlsCard(t *testing.T) {
	a := v2App(t)
	a.cfg.RetroArchDir = a.p("ra")
	w := func(p, s string) { os.MkdirAll(filepath.Dir(p), 0o755); os.WriteFile(p, []byte(s), 0o644) }
	w(filepath.Join(a.cfg.RetroArchDir, "retroarch.exe"), "x")
	w(filepath.Join(a.cfg.RetroArchDir, "cores", "nestopia_libretro.dll"), "x")
	rows := func(id string) map[string]string {
		m := map[string]string{}
		for _, r := range a.controlsFor(a.byID[id])["rows"].([]any) {
			m[r.(map[string]any)["panel"].(string)] = r.(map[string]any)["does"].(string)
		}
		return m
	}
	if exists(a.raExe()) && exists(a.corePath("nestopia")) {
		if m := rows("nA"); m["A"] != "B" || m["B"] != "A" || m["LB"] != "" {
			t.Fatalf("default NES layout: %v", m)
		}
		// a core remap: panel A (RetroPad B) acts as A, panel X (RetroPad Y) is switched off, the left bumper is D-pad Left
		w(filepath.Join(a.cfg.RetroArchDir, "config", "remaps", "Nestopia", "Nestopia.rmp"), "input_player1_btn_b = \"8\"\ninput_player1_btn_y = \"-1\"\ninput_player1_btn_l2 = \"6\"\ninput_player2_btn_b = \"0\"\n")
		if m := rows("nA"); m["A"] != "A" || m["X"] != "" || m["LT"] != "D-pad Left" || m["B"] != "A" {
			t.Fatalf("remapped NES layout: %v", m)
		}
		// a per-game remap wins over the core's
		w(filepath.Join(a.cfg.RetroArchDir, "config", "remaps", "Nestopia", "A.rmp"), "input_player1_btn_b = \"0\"\n")
		if m := rows("nA"); m["A"] != "B" {
			t.Fatalf("per-game remap: %v", m)
		}
	} else {
		t.Skip("core path layout differs here")
	}
	if len(a.controlsFor(a.byID["s1"])["rows"].([]any)) == 0 {
		t.Fatal("SNES has a card")
	}
	// CRT presets: none installed, then one
	if a.crtShader("light") != "" {
		t.Fatal("no shaders yet")
	}
	w(filepath.Join(a.cfg.RetroArchDir, "shaders", "shaders_slang", "crt", "crt-geom.slangp"), "x")
	if a.crtShader("heavy") == "" || a.crtShader("light") == "" || a.crtShader("") != "" {
		t.Fatal("crt preset lookup")
	}
	w(filepath.Join(a.dir, "roms", "nes", "manuals", "A.pdf"), "%PDF")
	if _, k := a.manualFor(a.byID["nA"]); k != "pdf" {
		t.Fatal("manual lookup")
	}
}
