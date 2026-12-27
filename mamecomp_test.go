package main

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func compApp(t *testing.T) *App {
	a := &App{dir: t.TempDir()}
	a.cfg.MameDir = filepath.Join(a.dir, "mame")
	a.cfg.ImportFrom = filepath.Join(a.dir, "polycade")
	return a
}

func putFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func argAfter(args []string, flag string) string {
	if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return "(none)"
}

// Every disk runs on the same machine, so MAME would keep one resume point for all of them.
func TestComputerGamesKeepTheirOwnState(t *testing.T) {
	a := compApp(t)
	sys := systemByID["apple2"]
	drol := &Game{Sys: "apple2", Title: "Drol", Path: filepath.Join(a.dir, "apple2", "Drol.dsk")}
	mack := &Game{Sys: "apple2", Title: "Hard Hat Mack", Path: filepath.Join(a.dir, "apple2", "Hard Hat Mack.dsk")}
	putFile(t, a.p("computers.json"), `{"apple2":{"drol":{"start":["12 Space"]}}}`)
	one, two := a.machineArgs(drol, sys, true), a.machineArgs(mack, sys, true)
	if one[0] != "apple2ee" || argAfter(one, "-flop1") != drol.Path || argAfter(one, "-gameio") != "joy" {
		t.Errorf("not the machine with the disk in it and a joystick: %q", one)
	}
	for _, f := range []string{"-statename", "-cfg_directory"} {
		if argAfter(one, f) == argAfter(two, f) {
			t.Errorf("two games share %s %s", f, argAfter(one, f))
		}
	}
	if !slices.Contains(one, "-autosave") || slices.Contains(a.machineArgs(drol, sys, false), "-autosave") {
		t.Error("resume is not what turns -autosave on")
	}
	if argAfter(one, "-autoboot_script") == "(none)" || argAfter(two, "-autoboot_script") != "(none)" {
		t.Error("only the game with start keys should get a start script")
	}
	if len(a.listStates(drol)) != 0 {
		t.Error("a resume point before there is one")
	}
	putFile(t, filepath.Join(a.cfg.MameDir, "sta", filepath.FromSlash(argAfter(one, "-statename")), "auto.sta"), "x")
	if len(a.listStates(drol)) != 1 || len(a.listStates(mack)) != 0 {
		t.Error("the resume point belongs to the game that made it, and only to it")
	}
	if s := argAfter(a.machineArgs(drol, sys, true), "-autoboot_script"); s != "(none)" {
		t.Error("start keys typed into a resumed game")
	}
	if s := argAfter(a.machineArgs(drol, sys, false), "-autoboot_script"); s == "(none)" {
		t.Error("no start keys for a fresh start when a resume point exists")
	}
	if got := mameStateName(&Game{Sys: "arcade", Path: "x/dkong.zip"}); got != "dkong" {
		t.Errorf("an arcade game's resume point moved to %q", got)
	}
}

// The controls are added to the file mame.ini already names, not put in its place.
func TestComputerControls(t *testing.T) {
	a := compApp(t)
	sys := systemByID["apple2"]
	type cfgFile struct {
		Systems []struct {
			Name  string `xml:"name,attr"`
			Ports []struct {
				Type string   `xml:"type,attr"`
				Mask int      `xml:"mask,attr"`
				Tag  string   `xml:"tag,attr"`
				Seq  []string `xml:"newseq"`
			} `xml:"input>port"`
		} `xml:"system"`
	}
	read := func(cg compGame) (c cfgFile) {
		t.Helper()
		if err := xml.Unmarshal(a.machineControls(sys, cg), &c); err != nil {
			t.Fatal(err)
		}
		return
	}
	keys := func(c cfgFile) map[string]string {
		m := map[string]string{}
		for _, p := range c.Systems[len(c.Systems)-1].Ports {
			for name, k := range apple2Keys {
				if p.Type == "KEYBOARD" && k.port == p.Tag && k.mask == p.Mask {
					m[name] = p.Seq[0]
				}
			}
		}
		return m
	}
	c := read(compGame{})
	if len(c.Systems) != 1 || c.Systems[0].Name != "apple2ee" {
		t.Fatalf("systems: %+v", c.Systems)
	}
	k := keys(c)
	if k["space"] != "KEYCODE_SPACE OR JOYCODE_1_BUTTON3" || k["return"] != "KEYCODE_ENTER OR JOYCODE_1_BUTTON4 OR JOYCODE_1_START" {
		t.Errorf("default keys: %q", k)
	}
	putFile(t, filepath.Join(a.cfg.MameDir, "mame.ini"), "ctrlrpath   ctrlr\nctrlr    polycade\n")
	putFile(t, filepath.Join(a.cfg.MameDir, "ctrlr", "polycade.cfg"), `<?xml version="1.0"?><mameconfig version="10"><system name="default"><input><port type="UI_CANCEL"><newseq type="standard">NONE</newseq></port></input></system></mameconfig>`)
	c = read(compGame{Keys: map[string]string{"x": "", "a": "Space", "left": "D", "lb": "nokey"}})
	if len(c.Systems) != 2 || c.Systems[0].Name != "default" {
		t.Fatalf("the controller file mame.ini names was lost: %+v", c.Systems)
	}
	k = keys(c)
	if k["space"] != "KEYCODE_SPACE OR JOYCODE_1_BUTTON1" || !strings.Contains(k["d"], "HAT1LEFT") || k["1"] != "" {
		t.Errorf("a game's own keys: %q", k)
	}
	sys = systemByID["apple2gs"]
	for _, p := range read(compGame{}).Systems[1].Ports {
		if p.Type == "KEYBOARD" {
			t.Error("IIe keys on a IIGS")
		}
	}
}

func TestComputerStartKeys(t *testing.T) {
	sys := systemByID["apple2"]
	lua := startScript(sys, []string{"8 Space", "14 Ctrl-C", "20 button 1", "25 stick left", "30 stick center"})
	for _, want := range []string{`{8,0.12,{{":X6","Space",1}}}`, `{14,0.12,{{":keyb_special","Control",1},{":X3","c  C",1}}}`,
		`{20,0.25,{{":gameio:joy:joystick_buttons","P1 Button 1",1}}}`, `{25,0,{{":gameio:joy:joystick_1_x","P1 Joystick X",0}`} {
		if !strings.Contains(lua, want) {
			t.Errorf("no %s in\n%s", want, lua)
		}
	}
	for _, bad := range []string{"", "Space", "x Space", "-1 Space", "9999 Space", "NaN Space", "5 stick sideways", "5 button 3", `5 "]] os.exit()`} {
		if got := startScript(sys, []string{bad}); got != "" {
			t.Errorf("step %q was taken", bad)
		}
	}
	a := compApp(t)
	putFile(t, a.p("computers.json"), `{"apple2": oops`)
	if cg := a.compGameFor(&Game{Sys: "apple2", Path: "Drol.dsk"}); cg.Start != nil || cg.Keys != nil {
		t.Error("something read from a broken computers.json")
	}
}

func TestComputerSystems(t *testing.T) {
	a := compApp(t)
	sys := systemByID["apple2"]
	if len(a.missingBIOS(sys)) != 1 {
		t.Error("a missing apple2ee.zip is not reported")
	}
	if n := a.setupNeeds(sys); len(n) != 1 || n[0].File != "apple2ee.zip" || n[0].Dir != filepath.Join(a.cfg.MameDir, "roms") {
		t.Errorf("What It Needs: %+v", n)
	}
	putFile(t, filepath.Join(a.cfg.ImportFrom, "mame", "roms", "apple2ee.zip"), "x")
	if m := a.missingBIOS(sys); len(m) != 0 {
		t.Errorf("Polycade's MAME has the ROM, still missing %v", m)
	}
	if n := a.setupNeeds(sys); len(n) != 0 {
		t.Errorf("Polycade's MAME has the ROM, What It Needs still asks: %+v", n)
	}
	for folder, id := range map[string]string{"apple2": "apple2", "Apple2e": "apple2", "apple2gs": "apple2gs", "iigs": "apple2gs"} {
		if s := a.resolveFolder(filepath.Join(a.dir, folder)); s == nil || s.ID != id {
			t.Errorf("folder %s: %v", folder, s)
		}
	}
	// the disk's name is not an arcade set's
	g := &Game{Sys: "apple2", Path: filepath.Join(a.dir, "apple2", "Drol.dsk")}
	if isArcadeGame(g) || a.needsBezel(g) || a.bezelFinder()(g) || sysKind(sys) != "computer" {
		t.Error("an Apple II disk is treated as an arcade set")
	}
	if !systemByID["mame"].romSet() || systemByID["nope"].romSet() {
		t.Error("romSet")
	}
}
