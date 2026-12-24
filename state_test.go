package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRA behaves like RetroArch's UDP command port: SAVE_STATE writes its current-slot file a little later,
// in two parts, then a screenshot; LOAD_STATE reads that file back.
type fakeRA struct {
	mu      sync.Mutex
	file    string // "" = a core with no save-state support
	state   string
	msgs    []string
	conn    net.PacketConn
	noThumb bool
}

func startFake(t *testing.T, file string) *fakeRA {
	c, err := net.ListenPacket("udp", "127.0.0.1:55355")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRA{file: file, conn: c, state: "boot"}
	go func() {
		buf := make([]byte, 2048)
		for {
			n, _, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			cmd := string(buf[:n])
			f.mu.Lock()
			switch {
			case cmd == "SAVE_STATE" && f.file != "":
				st, file, noThumb := f.state, f.file, f.noThumb
				go func() {
					time.Sleep(150 * time.Millisecond)
					h, _ := os.Create(file)
					h.WriteString(st[:len(st)/2])
					time.Sleep(120 * time.Millisecond)
					h.WriteString(st[len(st)/2:])
					h.Close()
					if !noThumb {
						time.Sleep(300 * time.Millisecond)
						os.WriteFile(file+".png", []byte("png of "+st), 0o644)
					}
				}()
			case cmd == "LOAD_STATE" && f.file != "":
				if b, err := os.ReadFile(f.file); err == nil {
					f.state = string(b)
				}
			case strings.HasPrefix(cmd, "SHOW_MSG "):
				f.msgs = append(f.msgs, cmd[9:])
			}
			f.mu.Unlock()
		}
	}()
	return f
}
func (f *fakeRA) set(s string) { f.mu.Lock(); f.state = s; f.mu.Unlock() }
func (f *fakeRA) get() string  { f.mu.Lock(); defer f.mu.Unlock(); return f.state }

func TestSlots(t *testing.T) {
	for _, scratchName := range []string{"Burger Time (USA).state", "Burger Time (USA).state3"} {
		dir := t.TempDir()
		a := &App{dir: dir}
		g := &Game{ID: "x", Sys: "nes", Path: `/roms/nes/Burger Time (USA).zip`, Title: "BurgerTime"}
		sd := a.stateDir(g)
		os.MkdirAll(sd, 0o755)
		os.WriteFile(filepath.Join(sd, "Burger Time (USA).state.auto"), []byte("auto"), 0o644)
		os.WriteFile(filepath.Join(sd, "Burger Time (USA).state2"), []byte("legacy-two"), 0o644) // slot 2 from an older Jollycade
		scratch := filepath.Join(sd, scratchName)
		f := startFake(t, scratch)
		s := &Session{g: g, sys: systemByID["nes"]}

		f.set("level-one-AAAA")
		if err := a.saveSlot(s, "1"); err != nil {
			t.Fatalf("%s save1: %v", scratchName, err)
		}
		f.set("level-two-BBBBBB")
		if err := a.saveSlot(s, "3"); err != nil {
			t.Fatalf("%s save3: %v", scratchName, err)
		}
		b1, _ := os.ReadFile(a.statePath(g, "1"))
		b3, _ := os.ReadFile(a.statePath(g, "3"))
		p1, _ := os.ReadFile(a.statePath(g, "1") + ".png")
		if string(b1) != "level-one-AAAA" || string(b3) != "level-two-BBBBBB" || string(p1) != "png of level-one-AAAA" {
			t.Fatalf("%s slot contents wrong: %q %q %q", scratchName, b1, b3, p1)
		}
		ls := a.listStates(g)
		got := ""
		for _, m := range ls {
			got += m["slot"].(string)
			if m["thumb"].(bool) {
				got += "t"
			}
			got += " "
		}
		want := "auto 1t 2 3t "
		if scratchName == "Burger Time (USA).state3" { // RetroArch's own file must not show up as a slot by itself
			want = "auto 1t 2 3t "
		}
		if got != want {
			t.Fatalf("%s list = %q want %q", scratchName, got, want)
		}

		f.set("died-later")
		if err := a.loadSlot(s, "1"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(150 * time.Millisecond)
		if f.get() != "level-one-AAAA" {
			t.Fatalf("%s load1 gave %q", scratchName, f.get())
		}
		a.loadSlot(s, "2") // legacy file
		time.Sleep(150 * time.Millisecond)
		if f.get() != "legacy-two" {
			t.Fatalf("%s legacy load gave %q", scratchName, f.get())
		}
		if err := a.loadSlot(s, "4"); err == nil {
			t.Fatal("empty slot should fail")
		}

		// a fresh session that loads before it has ever saved: must discover the emulator's file first
		s2 := &Session{g: g, sys: systemByID["nes"]}
		f.set("fresh-session-state")
		if err := a.loadSlot(s2, "3"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(150 * time.Millisecond)
		if f.get() != "level-two-BBBBBB" {
			t.Fatalf("%s fresh load gave %q", scratchName, f.get())
		}
		b1, _ = os.ReadFile(a.statePath(g, "1"))
		if string(b1) != "level-one-AAAA" {
			t.Fatalf("slot 1 was disturbed: %q", b1)
		}
		// overwrite slot 1 with no screenshot: the old picture must stop being offered
		f.mu.Lock()
		f.noThumb = true
		f.mu.Unlock()
		time.Sleep(1100 * time.Millisecond)
		old := time.Now().Add(-time.Hour)
		os.Chtimes(a.statePath(g, "1")+".png", old, old)
		f.set("overwrite")
		if err := a.saveSlot(s, "1"); err != nil {
			t.Fatal(err)
		}
		for _, m := range a.listStates(g) {
			if m["slot"] == "1" && m["thumb"].(bool) {
				t.Fatal("stale picture still offered")
			}
		}
		f.conn.Close()
		time.Sleep(50 * time.Millisecond)
		t.Logf("%s ok", scratchName)
	}
	// a core that cannot save
	dir := t.TempDir()
	a := &App{dir: dir}
	g := &Game{ID: "y", Sys: "nes", Path: `/roms/nes/Nope.zip`}
	os.MkdirAll(a.stateDir(g), 0o755)
	f := startFake(t, "")
	err := a.saveSlot(&Session{g: g, sys: systemByID["nes"]}, "1")
	f.conn.Close()
	if err == nil || exists(a.statePath(g, "1")) {
		t.Fatal("unsupported core should report failure and write nothing")
	}
	t.Log("unsupported core:", err)
}

// Two ROMs with the same file name in one system folder must not share numbered slots,
// and slots written by Jollycade 1.6.0 (no path hash) must still load.
func TestSlotNamesDoNotCollide(t *testing.T) {
	a := &App{dir: t.TempDir()}
	us := &Game{Sys: "nes", Path: `/roms/nes/USA/Tetris.zip`}
	eu := &Game{Sys: "nes", Path: `/roms/nes/Europe/Tetris.zip`}
	if a.statePath(us, "1") == a.statePath(eu, "1") {
		t.Fatalf("both ROMs use %s", a.statePath(us, "1"))
	}
	if a.statePath(us, "auto") != filepath.Join(a.stateDir(us), "Tetris.state.auto") {
		t.Fatalf("auto file must keep RetroArch's name: %s", a.statePath(us, "auto"))
	}
	sd := a.stateDir(us)
	os.MkdirAll(sd, 0o755)
	legacy := filepath.Join(sd, "Tetris.slot2.state")
	os.WriteFile(legacy, []byte("old"), 0o644)
	if got := a.slotRead(us, "2"); got != legacy {
		t.Fatalf("legacy slot not found: %s", got)
	}
	os.WriteFile(a.statePath(us, "2"), []byte("new"), 0o644)
	if got := a.slotRead(us, "2"); got != a.statePath(us, "2") {
		t.Fatalf("new slot should win over legacy: %s", got)
	}
	if got := a.slotRead(eu, "2"); got != legacy {
		t.Fatalf("other ROM should still see the shared legacy slot: %s", got)
	}
	if n := scratchFiles(sd, "Tetris"); len(n) != 0 {
		t.Fatalf("slot files mistaken for RetroArch scratch: %v", n)
	}
}

// A save that fails part-way must leave the save already in the slot alone,
// and must not leave temporary files behind in the saves folder.
func TestReplaceFileKeepsOldOnFailure(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "Game.slot1.state")
	os.WriteFile(dst, []byte("old save"), 0o644)

	if err := replaceFile(filepath.Join(dir, "missing"), dst); err == nil {
		t.Fatal("copying a missing file should fail")
	}
	if b, _ := os.ReadFile(dst); string(b) != "old save" {
		t.Fatalf("old save was damaged: %q", b)
	}
	// a source that cannot be read (a folder) fails after the temp file exists
	if err := replaceFile(dir, dst); err == nil {
		t.Fatal("copying a folder should fail")
	}
	if b, _ := os.ReadFile(dst); string(b) != "old save" {
		t.Fatalf("old save was damaged: %q", b)
	}

	src := filepath.Join(dir, "scratch")
	os.WriteFile(src, []byte("new save"), 0o644)
	if err := replaceFile(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "new save" {
		t.Fatalf("slot not replaced: %q", b)
	}
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("temporary file left behind: %s", e.Name())
		}
	}
}
