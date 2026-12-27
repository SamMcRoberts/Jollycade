package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What a system needs from its owner: the file by name, the other names that do instead,
// what it is, and the folder, which Jollycade can open.
func TestSetupNeeds(t *testing.T) {
	a := standaloneApp(t)
	sysDir := filepath.Join(a.retroArchDir(), "system")

	cd := a.setupNeeds(systemByID["segacd"])
	if len(cd) != 1 || cd[0].File != "bios_CD_U.bin" || cd[0].Alts != "or bios_CD_E.bin, bios_CD_J.bin" || cd[0].Dir != sysDir ||
		!strings.Contains(cd[0].What, "region") || !strings.Contains(cd[0].What, "does not download") {
		t.Fatalf("Sega CD: %+v", cd)
	}
	// one of the other names is enough
	os.MkdirAll(sysDir, 0o755)
	os.WriteFile(filepath.Join(sysDir, "bios_CD_E.bin"), []byte("x"), 0o644)
	if n := a.setupNeeds(systemByID["segacd"]); len(n) != 0 {
		t.Errorf("Sega CD with the European BIOS: %+v", n)
	}
	// a BIOS kept in a folder of its own is sent to that folder
	if n := a.setupNeeds(systemByID["neocd"]); len(n) != 1 || n[0].Dir != filepath.Join(sysDir, "neocd") || strings.Contains(n[0].File, "/") {
		t.Errorf("Neo Geo CD: %+v", n)
	}
	// two files, both needed: each is listed until it is there
	if n := a.setupNeeds(systemByID["intellivision"]); len(n) != 2 || n[0].File != "exec.bin" || n[1].File != "grom.bin" {
		t.Errorf("Intellivision: %+v", n)
	}
	os.WriteFile(filepath.Join(sysDir, "exec.bin"), []byte("x"), 0o644)
	if n := a.setupNeeds(systemByID["intellivision"]); len(n) != 1 || n[0].File != "grom.bin" {
		t.Errorf("Intellivision with exec.bin: %+v", n)
	}
	if n := a.setupNeeds(systemByID["nes"]); len(n) != 0 {
		t.Errorf("a system with no BIOS: %+v", n)
	}

	// the emulators that run by themselves: nothing to say until the emulator is there
	if n := a.setupNeeds(systemByID["switch"]); len(n) != 0 {
		t.Errorf("Switch before Eden is installed: %+v", n)
	}
	for _, e := range standalones {
		standIn(t, a.standaloneExe(e))
	}
	eden := filepath.Dir(a.standaloneExe(standalones["eden"]))
	sw := a.setupNeeds(systemByID["switch"])
	if len(sw) != 1 || sw[0].File != "prod.keys" || sw[0].Dir != filepath.Join(eden, "user", "keys") || !strings.Contains(sw[0].What, "your own Nintendo Switch") {
		t.Fatalf("Switch: %+v", sw)
	}
	if n := a.setupNeeds(systemByID["ps3"]); len(n) != 1 || n[0].File != "PS3UPDAT.PUP" || n[0].Dir != a.standaloneDir(standalones["rpcs3"]) || !strings.Contains(n[0].What, "playstation.com") {
		t.Errorf("PS3: %+v", n)
	}
	if n := a.setupNeeds(systemByID["ps2"]); len(n) != 1 || n[0].Dir != filepath.Join(a.standaloneDir(standalones["pcsx2"]), "bios") {
		t.Errorf("PS2: %+v", n)
	}
	os.WriteFile(filepath.Join(sw[0].Dir, "prod.keys"), []byte("keys"), 0o644)
	if n := a.setupNeeds(systemByID["switch"]); len(n) != 0 {
		t.Errorf("Switch with its keys: %+v", n)
	}

	// Settings carries the same list, and the folder is made before it is opened
	for _, row := range a.health()["systems"].([]map[string]any) {
		if row["id"] == "ps3" {
			if n, _ := row["needs"].([]need); len(n) != 1 || n[0].File != "PS3UPDAT.PUP" {
				t.Errorf("Settings on PS3: %v", row["needs"])
			}
		}
	}
	if err := a.openNeed("neocd", 0); err != nil || !exists(filepath.Join(sysDir, "neocd")) {
		t.Errorf("opening the Neo Geo CD folder: %v", err)
	}
	if a.openNeed("switch", 0) == nil || a.openNeed("nosuch", 0) == nil || a.openNeed("neocd", 5) == nil {
		t.Error("a system with nothing missing, an unknown one, or a need that is not there must be refused")
	}
}
