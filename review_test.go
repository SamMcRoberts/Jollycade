package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf16"
)

// A pad read outside XInput keeps its place while connected, and a place whose pad has gone
// is handed on. Only four places are read, so before 3.3.1 a cabinet that had seen four
// such pads come and go never read another until it was restarted.
func TestPadSlotsAreReused(t *testing.T) {
	live := map[string]bool{}
	on := func(p string) bool { return live[p] }
	var ord []string
	connect := func(p string) int {
		var i int
		ord, i = padSlot(ord, on, p)
		live[p] = true
		return i
	}
	if a, b := connect("a"), connect("b"); a != 0 || b != 1 {
		t.Fatalf("first two pads at %d and %d", a, b)
	}
	if i := connect("a"); i != 0 || len(ord) != 2 {
		t.Fatalf("a pad already there moved to %d of %d", i, len(ord))
	}
	// the same pad paired again and again under a new path each time, with another pad connected throughout
	for n := 0; n < 20; n++ {
		delete(live, ord[0])
		p := "bt-" + string(rune('a'+n))
		if i := connect(p); i != 0 {
			t.Fatalf("pairing %d: the pad went to place %d", n+1, i)
		}
		if ord[1] != "b" {
			t.Fatal("the pad that stayed connected lost its place")
		}
	}
	if len(ord) > padMax-4 {
		t.Fatalf("%d places for two pads: the next pad would not be read", len(ord))
	}
	// a pad that went and came back under its old path, its place not yet taken, gets it back
	delete(live, "b")
	if i := connect("b"); i != 1 {
		t.Fatalf("a returning pad went to %d", i)
	}
}

// The release an emulator was installed from is saved in the same write as where it is.
// It used to be set after the save: the last emulator installed lost it at the next start,
// and Update Emulators then downloaded that emulator again every time.
func TestEmulatorTagIsSaved(t *testing.T) {
	a := kindApp(t)
	a.setStandalone(standalones["eden"], filepath.Join(a.dir, "emulators", "eden", "eden-cli.exe"), "v0.2.1")
	b, err := os.ReadFile(a.p("config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if c.EmulatorTags["eden"] != "v0.2.1" || c.EmulatorExes["eden"] == "" {
		t.Fatalf("on disk after an install: tags %v, exes %v", c.EmulatorTags, c.EmulatorExes)
	}
	a.setStandaloneExe(standalones["eden"], "x.exe") // found again without a download: the tag stays
	if a.cfg.EmulatorTags["eden"] != "v0.2.1" {
		t.Fatal("finding the emulator again dropped its release")
	}
}

// Two writers of one file must not write into the same temporary file, and none is left behind.
func TestWriteFileAtomicTogether(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sub", "f.txt")
	one, two := bytes.Repeat([]byte("1"), 1<<20), bytes.Repeat([]byte("2"), 1<<20)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			b := one
			if i%2 == 1 {
				b = two
			}
			if err := writeFileAtomic(p, b); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	got, _ := os.ReadFile(p)
	if !bytes.Equal(got, one) && !bytes.Equal(got, two) {
		t.Fatalf("the file is a mix of two writes (%d bytes)", len(got))
	}
	if es, _ := os.ReadDir(filepath.Dir(p)); len(es) != 1 {
		t.Fatalf("left behind: %v", es)
	}
}

// A release file keeps to data\dl whatever its server calls it.
func TestDownloadNames(t *testing.T) {
	a := kindApp(t)
	if p, err := a.dlPath("pcsx2-v2.8.2-windows-x64-Qt.7z"); err != nil || p != a.p("data", "dl", "pcsx2-v2.8.2-windows-x64-Qt.7z") {
		t.Fatalf("an ordinary name: %q %v", p, err)
	}
	for _, n := range []string{"", ".", "..", "../x.7z", `..\x.7z`, "a/b.7z", `a\b.7z`, "/etc/x", `C:\x.7z`, "x:y.7z"} {
		if p, err := a.dlPath(n); err == nil {
			t.Errorf("%q was taken, as %s", n, p)
		}
	}
}

// The address a running copy leaves behind is only called when it is Jollycade's own shape.
func TestInstanceURL(t *testing.T) {
	if instanceURL(" http://127.0.0.1:54814/fae10a3e0e011f5a2585adee/\n") == "" {
		t.Fatal("Jollycade's own address was refused")
	}
	for _, s := range []string{"", "https://127.0.0.1:1/t/", "http://example.com/t/", "http://127.0.0.1/t/", "http://127.0.0.1:1/", "http://127.0.0.1:1/t",
		"http://127.0.0.1:1/t/x/", "http://127.0.0.1:1@example.com/t/", "http://u@127.0.0.1:1/t/", "http://127.0.0.1:1/t/?a=1", "file:///c:/x", "http://localhost:1/t/"} {
		if instanceURL(s) != "" {
			t.Errorf("%q would be called", s)
		}
	}
}

// A bezel's layout is read as XML: a script in it is found whatever case or encoding hides it.
func TestLayoutScript(t *testing.T) {
	plain := `<?xml version="1.0"?><mamelayout version="2"><element name="bezel"><image file="b.png"/></element><view name="v"><screen index="0"><bounds x="0" y="0" width="4" height="3"/></screen></view></mamelayout>`
	if why := layoutTrouble([]byte(plain)); why != "" {
		t.Fatalf("a plain layout was refused: %s", why)
	}
	script := strings.Replace(plain, "<view", `<script><![CDATA[print("x")]]></script><view`, 1)
	u16 := []byte{0xFF, 0xFE}
	for _, c := range utf16.Encode([]rune(script)) {
		u16 = append(u16, byte(c), byte(c>>8))
	}
	for name, lay := range map[string][]byte{
		"a script":             []byte(script),
		"a script in capitals": []byte(strings.ReplaceAll(script, "script", "SCRIPT")),
		"a script, spaced":     []byte(strings.Replace(script, "<script>", "<script\n>", 1)),
		"UTF-16":               u16, // the bytes "<script" are nowhere in it
		"another encoding":     []byte(strings.Replace(script, `<?xml version="1.0"?>`, `<?xml version="1.0" encoding="utf-16"?>`, 1)),
		"not XML":              []byte("<mamelayout><view></mamelayout>"),
	} {
		if layoutTrouble(lay) == "" {
			t.Errorf("%s got through", name)
		}
	}
	// and through the whole check of a bezel zip
	mk := func(lay []byte) []byte {
		var b bytes.Buffer
		zw := zip.NewWriter(&b)
		w, _ := zw.Create("default.lay")
		w.Write(lay)
		zw.Close()
		return b.Bytes()
	}
	if err := checkBezelZip(mk([]byte(plain))); err != nil {
		t.Fatalf("a plain bezel: %v", err)
	}
	if err := checkBezelZip(mk(u16)); err == nil {
		t.Fatal("a bezel with a UTF-16 script was kept")
	}
}

// The pause menu opening, closing and Exit Game can arrive together. Run under the race
// detector, this fails without the lock on the session's frozen state.
func TestPauseStateTogether(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep program here")
	}
	a := kindApp(t)
	cmd := exec.Command(sleep, "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	s := &Session{cmd: cmd, sys: &System{ID: "mame", Emu: "mame"}, g: &Game{ID: "g", Sys: "mame", Title: "G"}, done: make(chan struct{})}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); a.openMenu(s) }()
		go func() { defer wg.Done(); a.closeMenu(s) }()
	}
	wg.Wait()
	a.closeMenu(s)
	s.pauseMu.Lock()
	frozen := s.suspended
	s.pauseMu.Unlock()
	if frozen {
		t.Fatal("the game was left frozen with the menu shut")
	}
}
