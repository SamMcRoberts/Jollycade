package main

// Computers MAME runs. An arcade set is a machine of its own, started by name. A computer is one
// machine that every game shares, with the game as a disk in its drive. Left to itself MAME would
// then keep one resume point and one set of controls for the whole system, so each game gets its
// own of both here.
//
// The machines are typed on, and the control panel has no keys: the panel's spare buttons type the
// few keys games ask for, and computers.json beside config.json can say more, game by game.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// machineKey is one key of an emulated keyboard: the MAME input port it is on, its bit, and the
// name MAME gives it.
type machineKey struct {
	port  string
	mask  int
	field string
}

// apple2Keys is the Apple IIe keyboard, by the names computers.json uses.
var apple2Keys = func() map[string]machineKey {
	m := map[string]machineKey{"ctrl": {":keyb_special", 0x08, "Control"}}
	for port, row := range [][]string{
		{"Esc", "1  !", "2  @", "3  #", "4  $", "5  %", "6  ^", "7  &", "8  *", "9  ("},
		{"Tab", "q  Q", "w  W", "e  E", "r  R", "t  T", "y  Y", "u  U", "i  I", "o  O"},
		{"a  A", "d  D", "s  S", "h  H", "f  F", "g  G", "j  J", "k  K", ";  :", "l  L"},
		{"z  Z", "x  X", "c  C", "v  V", "b  B", "n  N", "m  M", ",  <", ".  >", "/  ?"},
		{"", "", "", "", "", "", "\\  |", "=  +", "0  )", "-  _"},
		{"", "", "", "", "", "", "`  ~", "p  P", "[  {", "]  }"},
		{"", "", "", "", "", "", "Return", "↑", "Space", "'  \""},
		{"", "", "", "", "", "", "Delete", "↓", "←", "→"},
	} {
		for bit, field := range row {
			if field == "" {
				continue
			}
			name, _, _ := strings.Cut(field, "  ")
			if n := map[string]string{"↑": "up", "↓": "down", "←": "left", "→": "right"}[name]; n != "" {
				name = n
			}
			m[strings.ToLower(name)] = machineKey{":X" + strconv.Itoa(port), 1 << bit, field}
		}
	}
	return m
}()

// panelCodes: the control panel and pads as MAME names them, the stick as both a stick and a d-pad.
var panelCodes = map[string]string{
	"up": "JOYCODE_1_HAT1UP OR JOYCODE_1_YAXIS_UP_SWITCH", "down": "JOYCODE_1_HAT1DOWN OR JOYCODE_1_YAXIS_DOWN_SWITCH",
	"left": "JOYCODE_1_HAT1LEFT OR JOYCODE_1_XAXIS_LEFT_SWITCH", "right": "JOYCODE_1_HAT1RIGHT OR JOYCODE_1_XAXIS_RIGHT_SWITCH",
	"a": "JOYCODE_1_BUTTON1", "b": "JOYCODE_1_BUTTON2", "x": "JOYCODE_1_BUTTON3", "y": "JOYCODE_1_BUTTON4",
	"lb": "JOYCODE_1_BUTTON5", "rb": "JOYCODE_1_BUTTON6", "back": "JOYCODE_1_SELECT", "start": "JOYCODE_1_START",
}

var panelOrder = []string{"up", "down", "left", "right", "a", "b", "x", "y", "lb", "rb", "back", "start"}

// the keys every game gets: A and B are the joystick's own buttons
var panelKeys = map[string]string{"x": "space", "y": "return", "lb": "1", "rb": "2", "start": "return", "back": "esc"}

// compGame is what computers.json says about one game.
type compGame struct {
	Start []string          `json:"start"` // "<seconds after power on> <key, button 1, button 2, stick left...>"
	Keys  map[string]string `json:"keys"`  // panel control -> key; "" for none
}

// compGameFor reads the game's entry from computers.json: {"<system>": {"<title>": {...}}}.
func (a *App) compGameFor(g *Game) (cg compGame) {
	b, err := os.ReadFile(a.p("computers.json"))
	if err != nil {
		return
	}
	var all map[string]map[string]compGame
	if err := json.Unmarshal(b, &all); err != nil {
		logf("computers.json cannot be read: %v", err)
		return
	}
	title, _ := splitTitle(stem(g.Path))
	for name, e := range all[g.Sys] {
		if normKey(name) == normKey(title) {
			return e
		}
	}
	return
}

// mameStateName is the folder under MAME's sta where a game's resume point is kept.
func mameStateName(g *Game) string {
	if s := systemByID[g.Sys]; s != nil && s.Machine != "" {
		return s.ID + "/" + gameID(g.Path)
	}
	return stem(g.Path)
}

func (a *App) mameAutoState(g *Game) string {
	return filepath.Join(a.cfg.MameDir, "sta", filepath.FromSlash(mameStateName(g)), "auto.sta")
}

// mameRomDirs: where the computers' own ROMs can be, Jollycade's MAME first, then Polycade's.
func (a *App) mameRomDirs() []string {
	dirs := []string{filepath.Join(a.cfg.MameDir, "roms")}
	if a.cfg.ImportFrom != "" {
		dirs = append(dirs, filepath.Join(a.cfg.ImportFrom, "mame", "roms"))
	}
	return dirs
}

// machineArgs is MAME's command line for a game on a computer.
func (a *App) machineArgs(g *Game, sys *System, resume bool) []string {
	args := []string{sys.Machine, "-rompath", strings.Join(a.mameRomDirs(), ";"), "-skip_gameinfo"}
	args = append(append(args, sys.Media...), g.Path)
	args = append(args, "-statename", mameStateName(g),
		"-cfg_directory", filepath.Join(a.cfg.MameDir, "cfg", sys.ID, gameID(g.Path)))
	cg := a.compGameFor(g)
	dir := a.p("data", "mame")
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, "jollycade.cfg"), a.machineControls(sys, cg), 0o644); err != nil {
		logf("mame: controls for %s: %v", g.Title, err)
	} else {
		args = append(args, "-ctrlrpath", dir, "-ctrlr", "jollycade")
	}
	if resume {
		args = append(args, "-autosave")
	}
	args = append(args, "-state", "")
	if resume && exists(a.mameAutoState(g)) {
		return args // the game goes on from where it was: nothing to type
	}
	if lua := startScript(sys, cg.Start); lua != "" {
		p := filepath.Join(dir, "start.lua")
		if err := os.WriteFile(p, []byte(lua), 0o644); err != nil {
			logf("mame: start keys for %s: %v", g.Title, err)
		} else {
			args = append(args, "-autoboot_delay", "0", "-autoboot_script", p)
		}
	}
	return args
}

// machineControls is the controller file MAME is given: the one its own settings name, with the
// computer's controls added.
func (a *App) machineControls(sys *System, cg compGame) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "    <system name=\"%s\">\n        <input>\n", sys.Machine)
	// a stick that reports as a d-pad moves the joystick too
	for _, ax := range [][3]string{{"X", "LEFT", "RIGHT"}, {"Y", "UP", "DOWN"}} {
		fmt.Fprintf(&b, "            <port type=\"P1_AD_STICK_%s\">\n                <newseq type=\"decrement\">KEYCODE_%s OR JOYCODE_1_HAT1%s</newseq>\n                <newseq type=\"increment\">KEYCODE_%s OR JOYCODE_1_HAT1%s</newseq>\n            </port>\n",
			ax[0], ax[1], ax[1], ax[2], ax[2])
	}
	if sys.Keys != nil {
		codes := map[machineKey]string{} // two controls can type one key
		var order []machineKey
		for _, c := range panelOrder {
			name, own := cg.Keys[c]
			if !own {
				name = panelKeys[c]
			}
			if name == "" {
				continue
			}
			k, ok := sys.Keys[strings.ToLower(name)]
			if !ok {
				logf("computers.json: %s has no key called %q", sys.Name, name)
				continue
			}
			if codes[k] == "" {
				order = append(order, k)
			} else {
				codes[k] += " OR "
			}
			codes[k] += panelCodes[c]
		}
		for _, k := range order {
			fmt.Fprintf(&b, "            <port tag=\"%s\" type=\"KEYBOARD\" mask=\"%d\" defvalue=\"0\">\n                <newseq type=\"standard\">%s OR %s</newseq>\n            </port>\n",
				k.port, k.mask, hostKey(k), codes[k])
		}
	}
	b.WriteString("        </input>\n    </system>\n")
	const end = "</mameconfig>"
	base := a.mameController()
	i := strings.LastIndex(base, end)
	if i < 0 {
		base, i = "<?xml version=\"1.0\"?>\n<mameconfig version=\"10\">\n"+end+"\n", len("<?xml version=\"1.0\"?>\n<mameconfig version=\"10\">\n")
	}
	return []byte(base[:i] + b.String() + base[i:])
}

// hostKey keeps a real keyboard's own key working beside the panel.
func hostKey(k machineKey) string {
	name, _, _ := strings.Cut(k.field, "  ")
	if n := map[string]string{"Return": "ENTER", "Delete": "BACKSPACE", "↑": "UP", "↓": "DOWN", "←": "LEFT", "→": "RIGHT", "Control": "LCONTROL",
		"\\": "BACKSLASH", "=": "EQUALS", "-": "MINUS", "`": "TILDE", "[": "OPENBRACE", "]": "CLOSEBRACE", "'": "QUOTE", ";": "COLON",
		",": "COMMA", ".": "STOP", "/": "SLASH"}[name]; n != "" {
		name = n
	}
	return "KEYCODE_" + strings.ToUpper(name)
}

// mameController reads the controller file mame.ini names, "" when there is none.
func (a *App) mameController() string {
	ini, err := os.ReadFile(filepath.Join(a.cfg.MameDir, "mame.ini"))
	if err != nil {
		return ""
	}
	val := map[string]string{"ctrlrpath": "ctrlr"}
	for _, l := range strings.Split(string(ini), "\n") {
		if f := strings.Fields(l); len(f) > 1 && (f[0] == "ctrlr" || f[0] == "ctrlrpath") {
			val[f[0]] = strings.Trim(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), f[0])), `"`)
		}
	}
	if val["ctrlr"] == "" {
		return ""
	}
	for _, d := range strings.Split(val["ctrlrpath"], ";") {
		if !filepath.IsAbs(d) {
			d = filepath.Join(a.cfg.MameDir, d)
		}
		if b, err := os.ReadFile(filepath.Join(d, val["ctrlr"]+".cfg")); err == nil {
			return string(b)
		}
	}
	return ""
}

// startScript turns a game's start steps into the script MAME runs at power on. The disk loads at
// full speed with the sound off until the last step is done, then the game runs as normal.
func startScript(sys *System, steps []string) string {
	var ev strings.Builder
	n := 0
	for _, s := range steps {
		at, what, _ := strings.Cut(strings.TrimSpace(s), " ")
		t, err := strconv.ParseFloat(at, 64)
		if err != nil || !(t >= 0 && t <= 600) {
			logf("computers.json: cannot read the start step %q", s)
			continue
		}
		var press []string // port, field, value
		add := func(port, field string, v int) {
			press = append(press, fmt.Sprintf("{%s,%s,%d}", luaStr(port), luaStr(field), v))
		}
		hold := 0.12
		what = strings.ToLower(strings.TrimSpace(what))
		switch {
		case what == "button 1" || what == "button 2":
			add(":gameio:joy:joystick_buttons", "P1 Button "+what[7:], 1)
			hold = 0.25
		case strings.HasPrefix(what, "stick "):
			x, y := 128, 128
			switch what[6:] {
			case "left":
				x = 0
			case "right":
				x = 255
			case "up":
				y = 0
			case "down":
				y = 255
			case "center":
			default:
				logf("computers.json: cannot read the start step %q", s)
				continue
			}
			add(":gameio:joy:joystick_1_x", "P1 Joystick X", x)
			add(":gameio:joy:joystick_1_y", "P1 Joystick Y", y)
			hold = 0 // until the next stick step, or the end
		default:
			name, ctrl := strings.CutPrefix(what, "ctrl-")
			k, ok := sys.Keys[name]
			if !ok {
				logf("computers.json: cannot read the start step %q", s)
				continue
			}
			if c := sys.Keys["ctrl"]; ctrl {
				add(c.port, c.field, 1)
			}
			add(k.port, k.field, 1)
		}
		fmt.Fprintf(&ev, " {%g,%g,{%s}},\n", t, hold, strings.Join(press, ","))
		n++
	}
	if n == 0 {
		return ""
	}
	return "local steps={\n" + ev.String() + "}\n" + startLua
}

func luaStr(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", " ").Replace(s) + `"`
}

const startLua = `local m=manager.machine
local held,sticks={},{}
local i,done=1,false
local function field(p) return m.ioport.ports[p[1]].fields[p[2]] end
m.video.throttled=false
m.sound.system_mute=true
emu.register_periodic(function()
 if done then return end
 local ok,err=pcall(function()
  local t=m.time:as_double()
  for n=#held,1,-1 do if t>=held[n][1] then held[n][2]:clear_value() table.remove(held,n) end end
  while steps[i] and t>=steps[i][1] do
   for _,p in ipairs(steps[i][3]) do
    local f=field(p)
    f:set_value(p[3])
    if steps[i][2]>0 then held[#held+1]={t+steps[i][2],f} else sticks[p[2]]=f end
   end
   i=i+1
  end
  if not steps[i] and #held==0 then done=true end
 end)
 if not ok then print("start keys: "..tostring(err)) done=true end
 if done then
  for _,h in ipairs(held) do h[2]:clear_value() end
  for _,f in pairs(sticks) do f:clear_value() end
  m.video.throttled=true
  m.sound.system_mute=false
 end
end)
`
