package main

// Cabinet lights. The LED strip on the back of a Polycade is driven by a small Bluetooth
// controller of the "ELK" family, the kind the Magic Lantern, Lotus Lantern and duoCo
// phone apps work. It has no wire to the PC: the only way in is Bluetooth Low Energy, one
// short write per command to a single characteristic. Jollycade speaks the same commands,
// so the lights can be set from Settings > General > Cabinet Lights without the phone.
//
// The command bytes differ a little between controllers of the family, so they live in a
// table (lights_models.json) taken from the open-source Home Assistant integration
// "elkbledom" (MIT licence, github.com/dave-code-ruiz/elkbledom). The controller is
// matched to its row by the name it advertises, and Controller Type lets the owner pick
// another row when the match is wrong.
//
// The controller cannot be asked what it is showing, so what Jollycade last sent is what
// it remembers. Nothing here runs until the owner opens Cabinet Lights: a cabinet with no
// Bluetooth, or no lights, never touches the radio.

import (
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed lights_models.json
var lightModelsJSON []byte

// cmdTok is one byte of a command: a fixed value, or the name of a value filled in when
// the command is sent ("r", "g", "b", "i" for brightness, "v" for an effect or a speed,
// "hh", "mm", "ss" and "dow" for the clock some controllers want first).
type cmdTok struct {
	b    byte
	name string
}

func (t *cmdTok) UnmarshalJSON(p []byte) error {
	if len(p) > 0 && p[0] == '"' {
		return json.Unmarshal(p, &t.name)
	}
	var n int
	if err := json.Unmarshal(p, &n); err != nil {
		return err
	}
	if n < 0 || n > 255 {
		return fmt.Errorf("command byte %d out of range", n)
	}
	t.b = byte(n)
	return nil
}

type lightModel struct {
	Name      string     `json:"name"`
	Handle    int        `json:"handle"` // set on a second row for the same name; see lightModelKey
	Write     string     `json:"w"`      // the 16-bit number of the characteristic written to, in hex
	On        []cmdTok   `json:"on"`
	Off       []cmdTok   `json:"off"`
	Color     []cmdTok   `json:"color"`
	Bright    []cmdTok   `json:"bright"`
	Effect    []cmdTok   `json:"effect"`
	Speed     []cmdTok   `json:"speed"`
	Handshake [][]cmdTok `json:"hs"`      // written once after connecting
	Restore   bool       `json:"restore"` // the handshake switches the strip off: switch it back on
	FX        string     `json:"fx"`      // which effect list it understands
}

type lightEffect struct {
	Name string
	N    byte
}

var lightTable = sync.OnceValue(func() (t struct {
	models  []lightModel
	effects map[string][]lightEffect
}) {
	var raw struct {
		Models  []lightModel        `json:"models"`
		Effects map[string][][2]any `json:"effects"`
	}
	if err := json.Unmarshal(lightModelsJSON, &raw); err != nil {
		logf("lights: the controller table could not be read: %v", err)
		return
	}
	t.models = raw.Models
	t.effects = map[string][]lightEffect{}
	for k, list := range raw.Effects {
		for _, e := range list {
			name, _ := e[0].(string)
			n, _ := e[1].(float64)
			if name != "" && n >= 0 && n <= 255 {
				t.effects[k] = append(t.effects[k], lightEffect{name, byte(n)})
			}
		}
	}
	return
})

// lightModelKey names a row: its name, with "#2" on a second row of the same name.
func lightModelKey(m *lightModel) string {
	if m.Handle != 0 {
		return m.Name + "#2"
	}
	return m.Name
}

// lightModelFor finds the row for a controller: the row the owner chose, else the longest
// name the advertised name starts with (so "MELK-OA21…" is not taken for plain "MELK").
func lightModelFor(name, chosen string) *lightModel {
	t := lightTable()
	var best *lightModel
	low := strings.ToLower(name)
	for i := range t.models {
		m := &t.models[i]
		if chosen != "" {
			if lightModelKey(m) == chosen {
				return m
			}
			continue
		}
		if m.Handle != 0 || !strings.HasPrefix(low, strings.ToLower(m.Name)) {
			continue
		}
		if best == nil || len(m.Name) > len(best.Name) {
			best = m
		}
	}
	return best
}

// fill turns a command into the bytes to write.
func fillCmd(cmd []cmdTok, vals map[string]int) []byte {
	if len(cmd) == 0 {
		return nil
	}
	out := make([]byte, len(cmd))
	for i, t := range cmd {
		if t.name == "" {
			out[i] = t.b
			continue
		}
		v := vals[t.name]
		if v < 0 {
			v = 0
		}
		if v > 255 {
			v = 255
		}
		out[i] = byte(v)
	}
	return out
}

// clockVals are the values a controller's clock handshake asks for.
func clockVals(now time.Time) map[string]int {
	dow := int(now.Weekday()) // the controllers count Monday as 1 and Sunday as 7
	if dow == 0 {
		dow = 7
	}
	return map[string]int{"hh": now.Hour(), "mm": now.Minute(), "ss": now.Second(), "dow": dow}
}

// effectName makes a table name readable: "crossfade_red_green" becomes "Crossfade Red Green".
func effectName(s string) string {
	parts := strings.Fields(strings.ReplaceAll(s, "_", " "))
	for i, p := range parts {
		if len(p) > 0 && p[0] >= 'a' && p[0] <= 'z' {
			parts[i] = string(p[0]-32) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

// LightState is what Jollycade knows of the cabinet lights: which controller, and what was
// last sent to it.
type LightState struct {
	Addr   string `json:"addr,omitempty"`  // the controller's Bluetooth address, twelve hex digits
	Name   string `json:"name,omitempty"`  // the name it advertises
	Model  string `json:"model,omitempty"` // the row the owner chose under Controller Type; "" = by name
	Off    bool   `json:"off,omitempty"`
	Color  string `json:"color,omitempty"`  // rrggbb
	Bright int    `json:"bright,omitempty"` // 1 to 100; 0 = never set
	Effect string `json:"effect,omitempty"` // the effect showing, by table name; "" = a plain color
	Speed  int    `json:"speed,omitempty"`  // 1 to 100; 0 = never set
}

// bleDevice is something heard advertising.
type bleDevice struct {
	Name string
	Addr uint64
	RSSI int
}

// bleLink is the radio. The Windows one is in ble_windows.go; the tests use a fake.
type bleLink interface {
	// scan listens for the time given and returns every device that gave a name.
	scan(d time.Duration) ([]bleDevice, error)
	// write connects to the device if it is not connected already, runs hello once per
	// connection and writes each frame to the characteristic. hello gets a function that
	// writes a frame, and returns false to say the connection is not usable.
	write(addr uint64, char uint16, hello func(send func([]byte) error) error, frames [][]byte) error
	// drop lets go of any connection.
	drop()
}

// newBLE makes the radio; nil where there is none (anything but Windows). Tests replace it.
var newBLE func() bleLink

var errNoBLE = errors.New("This build of Jollycade cannot use Bluetooth.")

func (a *App) bleLink() (bleLink, error) {
	if a.ble == nil {
		if newBLE == nil {
			return nil, errNoBLE
		}
		a.ble = newBLE()
	}
	return a.ble, nil
}

func parseAddr(s string) (uint64, bool) {
	s = strings.ReplaceAll(s, ":", "")
	if len(s) != 12 {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 16, 48)
	return n, err == nil
}

func fmtAddr(n uint64) string { return fmt.Sprintf("%012x", n) }

func parseColor(s string) (r, g, b int, ok bool) {
	if len(s) != 6 {
		return
	}
	n, err := strconv.ParseUint(s, 16, 24)
	if err != nil {
		return
	}
	return int(n >> 16), int(n >> 8 & 255), int(n & 255), true
}

func (a *App) lightState() LightState {
	a.stMu.Lock()
	defer a.stMu.Unlock()
	if a.st.Lights == nil {
		return LightState{}
	}
	return *a.st.Lights
}

func (a *App) setLightState(f func(l *LightState)) {
	a.stMu.Lock()
	if a.st.Lights == nil {
		a.st.Lights = &LightState{}
	}
	f(a.st.Lights)
	if *a.st.Lights == (LightState{}) {
		a.st.Lights = nil
	}
	a.saveStateUnlock()
}

// lightScan listens for controllers. Known ones come first, strongest signal first.
func (a *App) lightScan() ([]map[string]any, error) {
	a.bleMu.Lock()
	defer a.bleMu.Unlock()
	link, err := a.bleLink()
	if err != nil {
		return nil, err
	}
	devs, err := link.scan(6 * time.Second)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(devs, func(i, j int) bool {
		ki, kj := lightModelFor(devs[i].Name, "") != nil, lightModelFor(devs[j].Name, "") != nil
		if ki != kj {
			return ki
		}
		return devs[i].RSSI > devs[j].RSSI
	})
	out := make([]map[string]any, 0, len(devs))
	for _, d := range devs {
		out = append(out, map[string]any{"name": d.Name, "addr": fmtAddr(d.Addr), "rssi": d.RSSI, "known": lightModelFor(d.Name, "") != nil})
	}
	logf("lights: heard %d named Bluetooth devices", len(devs))
	return out, nil
}

// lightSend writes commands to the chosen controller. build makes them from its row, and
// returns nil when the controller has no such command.
func (a *App) lightSend(what string, build func(m *lightModel) [][]byte) error {
	l := a.lightState()
	addr, ok := parseAddr(l.Addr)
	if !ok {
		return errors.New("No lights are set up yet.")
	}
	m := lightModelFor(l.Name, l.Model)
	if m == nil {
		return errors.New("Jollycade does not know this kind of light controller. Try another under Controller Type.")
	}
	frames := build(m)
	if len(frames) == 0 {
		return errors.New("This kind of controller has no command for that.")
	}
	char, err := strconv.ParseUint(m.Write, 16, 16)
	if err != nil {
		return errors.New("The controller table is damaged.")
	}
	hello := func(send func([]byte) error) error {
		for _, f := range m.Handshake {
			if err := send(fillCmd(f, clockVals(time.Now()))); err != nil {
				return err
			}
			time.Sleep(60 * time.Millisecond)
		}
		if m.Restore && len(m.Handshake) > 0 && !l.Off && what != "off" {
			return send(fillCmd(m.On, nil))
		}
		return nil
	}
	a.bleMu.Lock()
	defer a.bleMu.Unlock()
	link, err := a.bleLink()
	if err != nil {
		return err
	}
	err = link.write(addr, uint16(char), hello, frames)
	if err != nil { // a controller that went to sleep or was unplugged drops the link: one fresh try
		link.drop()
		err = link.write(addr, uint16(char), hello, frames)
	}
	if err != nil {
		logf("lights: %s did not reach %s: %v", what, l.Name, err)
		return errors.New("The lights did not answer. Check that they have power and that no phone is connected to them: the controller talks to one thing at a time.")
	}
	return nil
}

// lightStatus is what the Cabinet Lights page shows.
func (a *App) lightStatus() map[string]any {
	l := a.lightState()
	out := map[string]any{"ok": true, "supported": newBLE != nil, "set": l.Addr != "", "name": l.Name, "on": !l.Off,
		"color": l.Color, "bright": l.Bright, "effect": l.Effect, "speed": l.Speed, "model": "", "chosen": l.Model}
	t := lightTable()
	var models []string
	for i := range t.models {
		models = append(models, lightModelKey(&t.models[i]))
	}
	out["models"] = models
	if m := lightModelFor(l.Name, l.Model); m != nil {
		out["model"] = lightModelKey(m)
		out["canColor"], out["canBright"], out["canSpeed"] = len(m.Color) > 0, len(m.Bright) > 0, len(m.Speed) > 0
		if len(m.Effect) > 0 {
			var fx [][2]string
			for _, e := range t.effects[m.FX] {
				fx = append(fx, [2]string{e.Name, effectName(e.Name)})
			}
			out["effects"] = fx
		}
	}
	return out
}

// hLights answers Settings > General > Cabinet Lights.
//
//	(nothing)        what is set up and what was last sent
//	?scan=1          listen for controllers (takes a few seconds)
//	?pick=ADDR&name= use this controller
//	?forget=1        stop using it
//	?model=KEY       treat it as this kind of controller ("" = go by its name)
//	?on=0|1  ?color=rrggbb  ?bright=1-100  ?effect=NAME  ?speed=1-100
func (a *App) hLights(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	fail := func(err error) { writeJSON(w, map[string]any{"ok": false, "error": err.Error()}) }
	done := func(err error, keep func(l *LightState)) {
		if err != nil {
			fail(err)
			return
		}
		a.setLightState(keep)
		writeJSON(w, a.lightStatus())
	}
	switch {
	case q.Get("scan") == "1":
		devs, err := a.lightScan()
		if err != nil {
			logf("lights: could not listen for controllers: %v", err)
			if !errors.Is(err, errNoBLE) {
				err = errors.New("Could not use Bluetooth. Check that it is switched on in Windows.")
			}
			fail(err)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "devices": devs})
	case q.Has("pick"):
		n, ok := parseAddr(q.Get("pick"))
		name := strings.TrimSpace(q.Get("name"))
		if !ok || name == "" || len(name) > 64 {
			fail(errors.New("That is not a light controller."))
			return
		}
		a.dropLights()
		a.setLightState(func(l *LightState) { *l = LightState{Addr: fmtAddr(n), Name: name} })
		logf("lights: using %s", name)
		writeJSON(w, a.lightStatus())
	case q.Get("forget") == "1":
		a.dropLights()
		a.setLightState(func(l *LightState) { *l = LightState{} })
		writeJSON(w, a.lightStatus())
	case q.Has("model"):
		key := q.Get("model")
		if key != "" && lightModelFor("", key) == nil {
			fail(errors.New("No such kind of controller."))
			return
		}
		a.dropLights() // the next command says hello the new kind's way
		a.setLightState(func(l *LightState) { l.Model = key })
		writeJSON(w, a.lightStatus())
	case q.Has("on"):
		on := q.Get("on") == "1"
		what := "off"
		if on {
			what = "on"
		}
		done(a.lightSend(what, func(m *lightModel) [][]byte {
			if on {
				return [][]byte{fillCmd(m.On, nil)}
			}
			return [][]byte{fillCmd(m.Off, nil)}
		}), func(l *LightState) { l.Off = !on })
	case q.Has("color"):
		cr, cg, cb, ok := parseColor(q.Get("color"))
		if !ok {
			fail(errors.New("That is not a color."))
			return
		}
		done(a.lightSend("color", func(m *lightModel) [][]byte {
			if len(m.Color) == 0 { // a white-only strip
				return nil
			}
			return [][]byte{fillCmd(m.On, nil), fillCmd(m.Color, map[string]int{"r": cr, "g": cg, "b": cb})}
		}), func(l *LightState) { l.Off, l.Color, l.Effect = false, strings.ToLower(q.Get("color")), "" })
	case q.Has("bright"):
		n, err := strconv.Atoi(q.Get("bright"))
		if err != nil || n < 1 || n > 100 {
			fail(errors.New("Brightness goes from 1 to 100."))
			return
		}
		done(a.lightSend("brightness", func(m *lightModel) [][]byte {
			if len(m.Bright) == 0 {
				return nil
			}
			return [][]byte{fillCmd(m.Bright, map[string]int{"i": n})}
		}), func(l *LightState) { l.Bright = n })
	case q.Has("effect"):
		name := q.Get("effect")
		done(a.lightSend("effect", func(m *lightModel) [][]byte {
			for _, e := range lightTable().effects[m.FX] {
				if e.Name == name && len(m.Effect) > 0 {
					return [][]byte{fillCmd(m.On, nil), fillCmd(m.Effect, map[string]int{"v": int(e.N)})}
				}
			}
			return nil
		}), func(l *LightState) { l.Off, l.Effect = false, name })
	case q.Has("speed"):
		n, err := strconv.Atoi(q.Get("speed"))
		if err != nil || n < 1 || n > 100 {
			fail(errors.New("Speed goes from 1 to 100."))
			return
		}
		done(a.lightSend("speed", func(m *lightModel) [][]byte {
			if len(m.Speed) == 0 {
				return nil
			}
			return [][]byte{fillCmd(m.Speed, map[string]int{"v": n})}
		}), func(l *LightState) { l.Speed = n })
	default:
		writeJSON(w, a.lightStatus())
	}
}

func (a *App) dropLights() {
	a.bleMu.Lock()
	defer a.bleMu.Unlock()
	if a.ble != nil {
		a.ble.drop()
	}
}

// hHardware reports what Windows says of the cabinet's input devices and, with ?ble=1,
// what is advertising over Bluetooth. It changes nothing: it is here so a question such as
// "can this keyboard's lights be set from the PC" is answered from the cabinet itself.
func (a *App) hHardware(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	fail := func(err error) { writeJSON(w, map[string]any{"ok": false, "error": err.Error()}) }
	size, _ := strconv.Atoi(q.Get("size"))
	switch {
	case q.Has("listen"): // ?listen=ID&secs=N: what the collection says by itself, for up to 30 seconds
		secs, _ := strconv.Atoi(q.Get("secs"))
		if secs < 1 || secs > 30 {
			secs = 5
		}
		reps, err := hidListen(q.Get("listen"), time.Duration(secs)*time.Second, size)
		if err != nil && len(reps) == 0 {
			fail(err)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "reports": reps})
		return
	case q.Has("get"): // ?get=ID&rid=N[&feature=1]: ask for the current report
		rid, _ := strconv.Atoi(q.Get("rid"))
		b, err := hidGet(q.Get("get"), byte(rid), size, q.Get("feature") == "1")
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "hex": hex.EncodeToString(b)})
		return
	case q.Has("send"): // ?send=ID&hex=...: one output report, to the Polycade keyboard only
		id := strings.ToLower(q.Get("send"))
		b, err := hex.DecodeString(q.Get("hex"))
		if !strings.HasPrefix(id, polycadeKB) || err != nil || len(b) == 0 || len(b) > 64 {
			fail(errors.New("Reports are only sent to the Polycade keyboard, as hex."))
			return
		}
		logf("hardware: sending %x to %s", b, id)
		if err := hidSend(id, b); err != nil {
			fail(err)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	out := map[string]any{"ok": true, "hid": hidDevices()}
	if r.URL.Query().Get("ble") == "1" {
		devs, err := a.lightScan()
		if err != nil {
			out["bleError"] = err.Error()
		}
		out["ble"] = devs
	}
	writeJSON(w, out)
}

// hidDevice is one HID collection Windows lists: which device, what kind of thing it says
// it is (usage page and usage) and how long its reports are. A collection on a
// vendor-defined page (0xFF00 and up) with an output or feature report is the only way a
// keyboard's lights could be set from the PC.
type hidDevice struct {
	ID      string   `json:"id"` // the vid, pid, interface and collection part of the path
	Product string   `json:"product,omitempty"`
	Page    uint16   `json:"usagePage"`
	Usage   uint16   `json:"usage"`
	In      uint16   `json:"inputBytes"`
	Out     uint16   `json:"outputBytes"`
	Feature uint16   `json:"featureBytes"`
	Err     string   `json:"error,omitempty"`
	Counts  []uint16 `json:"counts,omitempty"`
}

// hidReport is one report heard from a collection, with when it came.
type hidReport struct {
	Ms  int    `json:"ms"`
	Hex string `json:"hex"`
}

// polycadeKB is the backlit keyboard Polycade ships. Writes go to nothing else.
const polycadeKB = "vid_0e6a&pid_1620"
