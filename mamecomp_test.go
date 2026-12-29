package main

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	gs := &Game{Sys: "apple2gs", Title: "Paperboy", Path: filepath.Join(a.dir, "apple2gs", "Paperboy.2mg")}
	if slices.Contains(a.machineArgs(gs, systemByID["apple2gs"], true), "-autosave") {
		t.Error("a IIGS game is resumed, which MAME can't do")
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
	if len(c.Systems) != 2 || c.Systems[1].Name != "apple2ee" { // the first is the pads' numbers
		t.Fatalf("systems: %+v", c.Systems)
	}
	if x := string(a.machineControls(sys, compGame{})); !strings.Contains(x, `<mapdevice device="XInput Player 1" controller="JOYCODE_1" />`) {
		t.Error("another stick plugged in would take the first pad's place")
	}
	k := keys(c)
	if k["space"] != "KEYCODE_SPACE OR JOYCODE_1_BUTTON3" || k["return"] != "KEYCODE_ENTER OR JOYCODE_1_BUTTON4 OR JOYCODE_1_START" {
		t.Errorf("default keys: %q", k)
	}
	putFile(t, filepath.Join(a.cfg.MameDir, "mame.ini"), "ctrlrpath   ctrlr\nctrlr    polycade\n")
	putFile(t, filepath.Join(a.cfg.MameDir, "ctrlr", "polycade.cfg"), `<?xml version="1.0"?><mameconfig version="10"><system name="default"><input><port type="UI_CANCEL"><newseq type="standard">NONE</newseq></port></input></system></mameconfig>`)
	c = read(compGame{Keys: map[string]string{"x": "", "a": "Space", "left": "D", "lb": "nokey"}})
	if len(c.Systems) != 3 || c.Systems[1].Name != "default" || len(c.Systems[1].Ports) == 0 {
		t.Fatalf("the controller file mame.ini names was lost: %+v", c.Systems)
	}
	k = keys(c)
	if k["space"] != "KEYCODE_SPACE OR JOYCODE_1_BUTTON1" || !strings.Contains(k["d"], "HAT1LEFT") || k["1"] != "" {
		t.Errorf("a game's own keys: %q", k)
	}
	sys = systemByID["apple2gs"]
	seqs := map[string]string{}
	for _, p := range read(compGame{Keys: map[string]string{"a": "Command"}}).Systems[2].Ports {
		seqs[p.Type+p.Tag+strconv.Itoa(p.Mask)] = strings.Join(p.Seq, " | ")
	}
	// the mouse is MAME's player 1 there: the first pad has to move joystick 1 all the same
	for port, want := range map[string]string{
		"P2_AD_STICK_X0": "JOYCODE_1_XAXIS | JOYCODE_1_HAT1LEFT | JOYCODE_1_HAT1RIGHT", "P2_BUTTON2:gameio:joy:joystick_buttons32": "KEYCODE_ENTERPAD OR JOYCODE_1_BUTTON2",
		"P3_BUTTON1:gameio:joy:joystick_buttons64": "JOYCODE_2_BUTTON1 OR JOYCODE_3_BUTTON1",
		"KEYBOARD:macadb:KEY3128":                  "KEYCODE_LALT OR JOYCODE_1_BUTTON1", "KEYBOARD:macadb:KEY32": "KEYCODE_SPACE OR JOYCODE_1_BUTTON3",
	} {
		if seqs[port] != want {
			t.Errorf("IIGS %s: %q, want %q", port, seqs[port], want)
		}
	}
	if m := seqs["P1_MOUSE_X0"]; !strings.Contains(m, "JOYCODE_1_XAXIS_LEFT_SWITCH") || !strings.Contains(m, "MOUSECODE_4_XAXIS") {
		t.Errorf("IIGS mouse: %q", m)
	}
	if m := seqs["P1_BUTTON1:macadb:MOUSE01"]; !strings.HasPrefix(m, "JOYCODE_1_BUTTON1 OR MOUSECODE_1_BUTTON1") {
		t.Errorf("IIGS mouse button: %q", m)
	}
}

// The stick's mouse speed goes into the settings MAME keeps for the game, beside what is there.
func TestComputerMouseSpeed(t *testing.T) {
	f := filepath.Join(t.TempDir(), "x", "apple2gs.cfg")
	speeds := func() (x, y string) {
		t.Helper()
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var c struct {
			Systems []struct {
				Ports []struct {
					Type  string `xml:"type,attr"`
					Speed string `xml:"keydelta,attr"`
				} `xml:"input>port"`
			} `xml:"system"`
		}
		if err := xml.Unmarshal(b, &c); err != nil {
			t.Fatalf("%v in\n%s", err, b)
		}
		for _, s := range c.Systems {
			for _, p := range s.Ports {
				if p.Type == "P1_MOUSE_X" {
					x += p.Speed
				} else if p.Type == "P1_MOUSE_Y" {
					y += p.Speed
				}
			}
		}
		return
	}
	set := func(speed int, want string) {
		t.Helper()
		if err := setMouseSpeed(f, "apple2gs", speed); err != nil {
			t.Fatal(err)
		}
		if x, y := speeds(); x != want || y != want {
			t.Errorf("speed %d: %q and %q, want %q", speed, x, y, want)
		}
	}
	set(0, "8")
	set(16, "16")
	set(9999, "8")
	putFile(t, f, `<?xml version="1.0"?>
<mameconfig version="10">
    <system name="default" />
    <system name="apple2gs">
        <input>
            <keyboard tag=":macadb" enabled="1" />
            <port tag=":macadb:MOUSE1" type="P1_MOUSE_X" mask="255" defvalue="0" keydelta="3">
                <newseq type="standard">NONE</newseq>
            </port>
        </input>
        <video><target index="0" view="mine" /></video>
    </system>
</mameconfig>`)
	set(16, "16")
	if b, _ := os.ReadFile(f); !strings.Contains(string(b), `view="mine"`) || !strings.Contains(string(b), "<keyboard") {
		t.Errorf("the game's other settings were lost:\n%s", b)
	}
	putFile(t, f, `<mameconfig version="10"><system name="apple2gs"><video /></system></mameconfig>`)
	set(5, "5")
}

// The pads are joysticks 1 and 2 by what is connected, not by XInput slot: on a Polycade with the Yoke
// in, the panel is "XInput Player 2" and the only one.
func TestComputerPadNumbers(t *testing.T) {
	padMu.Lock()
	was := padSnap
	padMu.Unlock()
	t.Cleanup(func() { padMu.Lock(); padSnap = was; padMu.Unlock() })
	a := compApp(t)
	putFile(t, filepath.Join(a.cfg.MameDir, "mame.ini"), "ctrlr polycade\nctrlrpath ctrlr\n")
	putFile(t, filepath.Join(a.cfg.MameDir, "ctrlr", "polycade.cfg"), `<?xml version="1.0"?>
<mameconfig version="10">
	<system name="default">
		<input>
			<port type="P1_START"><newseq type="standard">JOYCODE_1_START</newseq></port>
			<mapdevice device="XInput Player 1" controller="JOYCODE_1" />
			<mapdevice device="XInput Player 2" controller="JOYCODE_2"></mapdevice>
			<mapdevice device="PID_0F01" controller="GUNCODE_1" />
		</input>
	</system>
</mameconfig>`)
	for _, c := range []struct {
		slots []int
		want  string
	}{
		{nil, "XInput Player 1=JOYCODE_1 XInput Player 2=JOYCODE_2 PID_0F01=GUNCODE_1"},
		{[]int{0}, "PID_0F01=GUNCODE_1 XInput Player 1=JOYCODE_1 product_205132be=JOYCODE_4"},
		{[]int{1}, "PID_0F01=GUNCODE_1 XInput Player 2=JOYCODE_1 product_205132be=JOYCODE_4"},
		{[]int{0, 1, 2, 3}, "PID_0F01=GUNCODE_1 XInput Player 1=JOYCODE_1 XInput Player 2=JOYCODE_2 XInput Player 3=JOYCODE_3 XInput Player 4=JOYCODE_4 product_205132be=JOYCODE_5"},
		{[]int{1, 3}, "PID_0F01=GUNCODE_1 XInput Player 2=JOYCODE_1 XInput Player 4=JOYCODE_2 product_205132be=JOYCODE_4"},
	} {
		for i := range padSnap {
			setPad(i, padState{On: slices.Contains(c.slots, i)})
		}
		var x struct {
			Systems []struct {
				Maps []struct {
					Device string `xml:"device,attr"`
					To     string `xml:"controller,attr"`
				} `xml:"input>mapdevice"`
				Ports []struct{} `xml:"input>port"`
			} `xml:"system"`
		}
		if err := xml.Unmarshal(a.machineControls(systemByID["apple2"], compGame{}), &x); err != nil {
			t.Fatal(err)
		}
		var got []string
		ports := 0
		for i, s := range x.Systems {
			ports += len(s.Ports)
			for _, m := range s.Maps {
				got = append(got, m.Device+"="+m.To)
				if i > 0 { // MAME would not read it
					t.Errorf("pads in slots %v: %s is not in the first section", c.slots, m.Device)
				}
			}
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("pads in slots %v:\n got %s\nwant %s", c.slots, g, c.want)
		}
		if ports < 5 {
			t.Errorf("pads in slots %v: the controls were lost", c.slots)
		}
	}
}

// The second player plays on any other pad. Some games read that player's button as the Apple's button 2.
func TestComputerSecondPlayer(t *testing.T) {
	a := compApp(t)
	for _, c := range []struct {
		cg         compGame
		two, three string
	}{
		{compGame{}, "KEYCODE_ENTERPAD OR JOYCODE_1_BUTTON2", "JOYCODE_2_BUTTON1 OR JOYCODE_3_BUTTON1"},
		{compGame{Pad2: true}, "JOYCODE_2_BUTTON1 OR JOYCODE_3_BUTTON1 OR JOYCODE_2_BUTTON2", "JOYCODE_2_BUTTON1 OR JOYCODE_3_BUTTON1"},
	} {
		x := string(a.machineControls(systemByID["apple2"], c.cg))
		for _, want := range []string{`mask="32" defvalue="0">` + "\n                <newseq type=\"standard\">" + c.two, `mask="64" defvalue="0">` + "\n                <newseq type=\"standard\">" + c.three,
			`<port type="P2_AD_STICK_X">` + "\n                <newseq type=\"standard\">JOYCODE_2_XAXIS OR JOYCODE_3_XAXIS<"} {
			if !strings.Contains(x, want) {
				t.Errorf("pad2 %v: no %s in\n%s", c.cg.Pad2, want, x)
			}
		}
		for _, l := range strings.Split(x, "\n") { // MAME takes no more than 16 codes, each OR being one
			if n := len(strings.Fields(l[strings.Index(l, ">")+1:])); strings.Contains(l, "<newseq") && n > 16 {
				t.Errorf("pad2 %v: %d codes in %s", c.cg.Pad2, n, l)
			}
		}
		if own := strings.Contains(x, "KEYCODE_ENTERPAD OR JOYCODE_1_BUTTON2"); own == c.cg.Pad2 {
			t.Errorf("pad2 %v: the first pad's button 2 is %v", c.cg.Pad2, own)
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
	if got := startScript(sys, []string{"5 mouse button"}); got != "" {
		t.Error("a mouse on an Apple IIe")
	}
	lua = startScript(systemByID["apple2gs"], []string{"5 mouse button", "8 button 1", "9 Command"})
	for _, want := range []string{`{":macadb:MOUSE0","Mouse Button 0",1}`, `{":gameio:joy:joystick_buttons","P2 Button 1",1}`, `{":macadb:KEY3","Command / Open Apple",1}`} {
		if !strings.Contains(lua, want) {
			t.Errorf("no %s in\n%s", want, lua)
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
