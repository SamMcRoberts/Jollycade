package main

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

// Settings and emulator updates change config values while a scan or a
// launch reads them. Run with -race: an unguarded map write and read here
// would crash the app.
func TestConfigSetWhileRead(t *testing.T) {
	a := &App{dir: t.TempDir()}
	snes := filepath.Join(a.dir, "roms", "my games")
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			a.setRomRoots([]string{filepath.Join(a.dir, fmt.Sprint("roms", i))})
			a.setFolderSystem(filepath.Join(a.dir, "roms", fmt.Sprint("folder", i)), "nes")
			a.setFolderSystem(snes, "snes")
			a.setRetroArchDir(filepath.Join(a.dir, fmt.Sprint("retroarch-", i)))
			a.setOpenBORExe(filepath.Join(a.dir, fmt.Sprint("openbor", i), "OpenBOR.exe"))
			a.stMu.Lock()
			a.st.Art = i%2 == 0
			a.st.Saver = i % 5
			a.stMu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		g := &Game{Sys: "snes"}
		for i := 0; i < 200; i++ {
			a.romRoots()
			a.resolveFolder(snes)
			a.raExe()
			a.openBORExe()
			a.artWanted(g)
			a.saverMinutes()
		}
	}()
	wg.Wait()
	if s := a.resolveFolder(snes); s == nil || s.ID != "snes" {
		t.Fatalf("assigned folder resolves to %v, want snes", s)
	}
	if r := a.romRoots(); len(r) != 1 || r[0] != filepath.Join(a.dir, "roms199") {
		t.Fatalf("romRoots = %v", r)
	}
}
