package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeBLE stands in for the radio: it hears what it is told to and keeps what is written.
type fakeBLE struct {
	mu      sync.Mutex
	devs    []bleDevice
	scanErr error
	fail    int      // this many writes fail before one works
	conn    uint64   // the address connected to; 0 = none
	wrote   []string // "char:hex" for every frame, hello frames included
	hellos  int
	drops   int
}

func (f *fakeBLE) scan(time.Duration) ([]bleDevice, error) { return f.devs, f.scanErr }
func (f *fakeBLE) write(addr uint64, char uint16, hello func(func([]byte) error) error, frames [][]byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail > 0 {
		f.fail--
		return errors.New("unreachable")
	}
	send := func(p []byte) error {
		f.wrote = append(f.wrote, hex.EncodeToString([]byte{byte(char >> 8), byte(char)})+":"+hex.EncodeToString(p))
		return nil
	}
	if f.conn != addr {
		f.conn = addr
		f.hellos++
		if err := hello(send); err != nil {
			return err
		}
	}
	for _, p := range frames {
		send(p)
	}
	return nil
}
func (f *fakeBLE) drop() { f.mu.Lock(); f.conn = 0; f.drops++; f.mu.Unlock() }
func (f *fakeBLE) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	w := f.wrote
	f.wrote = nil
	return w
}

func withFakeBLE(t *testing.T) *fakeBLE {
	f := &fakeBLE{}
	old := newBLE
	newBLE = func() bleLink { return f }
	t.Cleanup(func() { newBLE = old })
	return f
}

// The table is the whole of what Jollycade knows about these controllers: every row has to
// be usable, and the rows the cabinets are known to have must come out byte for byte.
func TestLightTable(t *testing.T) {
	tb := lightTable()
	if len(tb.models) < 20 {
		t.Fatalf("only %d controller rows were read", len(tb.models))
	}
	keys := map[string]bool{}
	for i := range tb.models {
		m := &tb.models[i]
		k := lightModelKey(m)
		if keys[k] {
			t.Errorf("two rows are called %s", k)
		}
		keys[k] = true
		if len(m.On) == 0 || len(m.Off) == 0 { // a few rows can do little else: white-only strips, and two that only switch and play
			t.Errorf("%s cannot be switched on and off", k)
		}
		if len(m.Write) != 4 {
			t.Errorf("%s: characteristic %q", k, m.Write)
		}
		if len(m.Effect) > 0 && len(tb.effects[m.FX]) == 0 {
			t.Errorf("%s takes effects but has no list of them (%s)", k, m.FX)
		}
		if lightModelFor("", k) != m {
			t.Errorf("%s is not found by its own key", k)
		}
	}
	for name, want := range map[string]string{"ELK-BLEDOM   ": "ELK-BLEDOM", "MELK-OA21  5C": "MELK-OA21", "MELK-XYZ": "MELK", "melk-oa10": "MELK-OA10", "ELK-BLEDOM0E12": "ELK-BLEDOM0E", "ELK-BLEDOB": "ELK-BLEDOB", "Some Speaker": ""} {
		got := ""
		if m := lightModelFor(name, ""); m != nil {
			got = lightModelKey(m)
		}
		if got != want {
			t.Errorf("%q matched %q, want %q", name, got, want)
		}
	}
	elk := lightModelFor("ELK-BLEDOM", "")
	for what, c := range map[string]struct {
		cmd  []cmdTok
		vals map[string]int
		want string
	}{
		"on":         {elk.On, nil, "7e0004f00001ff00ef"},
		"off":        {elk.Off, nil, "7e0004000000ff00ef"},
		"red":        {elk.Color, map[string]int{"r": 255}, "7e000503ff000000ef"},
		"brightness": {elk.Bright, map[string]int{"i": 50}, "7e000132ff00ff00ef"},
		"effect":     {elk.Effect, map[string]int{"v": 0x87}, "7e00038703000000ef"},
		"too big":    {elk.Color, map[string]int{"r": 999, "g": -4}, "7e000503ff000000ef"},
	} {
		if got := hex.EncodeToString(fillCmd(c.cmd, c.vals)); got != c.want {
			t.Errorf("%s: %s, want %s", what, got, c.want)
		}
	}
	if v := clockVals(time.Date(2026, 12, 27, 9, 5, 7, 0, time.UTC)); v["dow"] != 7 || v["hh"] != 9 || v["mm"] != 5 || v["ss"] != 7 { // a Sunday
		t.Errorf("clock: %v", v)
	}
	if got := effectName("crossfade_red_green"); got != "Crossfade Red Green" {
		t.Errorf("effect name: %q", got)
	}
}

// Cabinet Lights from finding the controller to forgetting it, against a radio that only
// records. What is sent is checked byte for byte, since a wrong byte is a light that
// does nothing and says nothing.
func TestCabinetLights(t *testing.T) {
	f := withFakeBLE(t)
	a := &App{dir: t.TempDir()}
	os.MkdirAll(a.p("data"), 0o755)
	get := func(q string) map[string]any {
		w := httptest.NewRecorder()
		a.hLights(w, httptest.NewRequest("GET", "/api/lights?"+q, nil))
		var r map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
			t.Fatalf("%s: %v in %s", q, err, w.Body.String())
		}
		return r
	}
	if r := get(""); r["ok"] != true || r["set"] != false || r["supported"] != true {
		t.Fatalf("at first: %v", r)
	}
	if r := get("on=1"); r["ok"] != false || len(f.take()) != 0 {
		t.Fatalf("a command with no lights set up: %v", r)
	}
	// finding: known controllers first, then by signal; a nameless device is not listed by the radio
	f.devs = []bleDevice{{"Kitchen Speaker", 0x1, -40}, {"MELK-OA21  5C", 0xbe1600005c01, -70}, {"ELK-BLEDOM", 0xbe1600000002, -55}}
	r := get("scan=1")
	devs, _ := r["devices"].([]any)
	if len(devs) != 3 || devs[0].(map[string]any)["name"] != "ELK-BLEDOM" || devs[1].(map[string]any)["addr"] != "be1600005c01" || devs[2].(map[string]any)["known"] != false {
		t.Fatalf("scan: %v", r)
	}
	for _, bad := range []string{"pick=zz&name=x", "pick=be1600005c01&name=", "pick=be16&name=MELK"} {
		if r := get(bad); r["ok"] != false {
			t.Fatalf("%s was taken: %v", bad, r)
		}
	}
	if r := get("pick=be1600005c01&name=MELK-OA21++5C"); r["set"] != true || r["model"] != "MELK-OA21" || r["canBright"] != true || len(r["effects"].([]any)) < 100 {
		t.Fatalf("pick: %v", r)
	}
	// the first command connects, says hello the MELK way, switches the strip back on, then does what was asked
	if r := get("color=FF8000"); r["ok"] != true || r["color"] != "ff8000" || r["on"] != true {
		t.Fatalf("color: %v", r)
	}
	want := []string{"fff3:7e0783", "fff3:7e0404", "fff3:7e0404f00001ff00ef", "fff3:7e0404f00001ff00ef", "fff3:7e000503ff800000ef"}
	if got := f.take(); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("first command wrote\n%v, want\n%v", got, want)
	}
	// later commands reuse the connection: no second hello
	if r := get("bright=25"); r["bright"] != float64(25) {
		t.Fatalf("brightness: %v", r)
	}
	if got := f.take(); len(got) != 1 || got[0] != "fff3:7e04011901ffff00ef" || f.hellos != 1 {
		t.Fatalf("brightness wrote %v after %d hellos", got, f.hellos)
	}
	if r := get("effect=rainbow_up"); r["effect"] != "rainbow_up" {
		t.Fatalf("effect: %v", r)
	}
	if got := f.take(); len(got) != 2 || got[1] != "fff3:7e05030106ffff00ef" {
		t.Fatalf("effect wrote %v", got)
	}
	if r := get("speed=75"); r["speed"] != float64(75) || f.take()[0] != "fff3:7e04024bffffff00ef" {
		t.Fatalf("speed: %v", r)
	}
	if r := get("color=0000ff"); r["effect"] != "" { // a color ends the effect
		t.Fatalf("a color left the effect showing: %v", r)
	}
	f.take()
	for _, bad := range []string{"color=red", "bright=0", "bright=101", "speed=x", "effect=no_such_effect", "model=NOPE"} {
		if r := get(bad); r["ok"] != false || len(f.take()) != 0 {
			t.Fatalf("%s: %v", bad, r)
		}
	}
	// off, with the link gone: one fresh try, which says hello again but does not switch the strip on
	if r := get("on=0"); r["on"] != false {
		t.Fatalf("off: %v", r)
	}
	f.take()
	f.fail = 1
	if r := get("on=0"); r["ok"] != true || f.drops == 0 {
		t.Fatalf("a dropped link was not tried again: %v", r)
	}
	if got := strings.Join(f.take(), " "); got != "fff3:7e0783 fff3:7e0404 fff3:7e0404000000ff00ef" {
		t.Fatalf("off after a dropped link wrote %s", got)
	}
	// lights that do not answer: an error the owner can act on, and what was showing is kept
	f.fail = 5
	if r := get("on=1"); r["ok"] != false || !strings.Contains(r["error"].(string), "did not answer") {
		t.Fatalf("unreachable lights: %v", r)
	}
	if r := get(""); r["on"] != false {
		t.Fatalf("a command that failed was remembered: %v", r)
	}
	f.fail = 0
	// another kind of controller: its own commands, and a new hello
	if r := get("model=ELK-BLEDOM"); r["model"] != "ELK-BLEDOM" || r["chosen"] != "ELK-BLEDOM" {
		t.Fatalf("model: %v", r)
	}
	get("on=1")
	if got := strings.Join(f.take(), " "); got != "fff3:7e0004f00001ff00ef" {
		t.Fatalf("as an ELK-BLEDOM, on wrote %s", got)
	}
	if r := get("model="); r["model"] != "MELK-OA21" || r["chosen"] != "" {
		t.Fatalf("back to going by name: %v", r)
	}
	// it is all in the state file, and forgetting clears it
	a.stMu.Lock()
	saved := a.st.Lights != nil && a.st.Lights.Addr == "be1600005c01" && a.st.Lights.Color == "0000ff" && a.st.Lights.Bright == 25
	a.stMu.Unlock()
	if !saved {
		t.Fatalf("not kept: %+v", a.st.Lights)
	}
	if r := get("forget=1"); r["set"] != false || a.st.Lights != nil {
		t.Fatalf("forget: %v, %+v", r, a.st.Lights)
	}
	// a white-only strip has no color command: it says so, and writes nothing
	get("pick=be1600000009&name=ELK-BTCW")
	if r := get("color=ff0000"); r["ok"] != false || r["canColor"] == true || len(f.take()) != 0 {
		t.Fatalf("a white-only strip took a color: %v", r)
	}
	get("forget=1")
	// no radio at all
	f.scanErr = errors.New("the Bluetooth radio is off or missing")
	if r := get("scan=1"); r["ok"] != false || !strings.Contains(r["error"].(string), "Bluetooth") {
		t.Fatalf("no radio: %v", r)
	}
	newBLE = nil
	a.ble = nil
	if r := get("scan=1"); r["ok"] != false || r["error"] != errNoBLE.Error() {
		t.Fatalf("a build without Bluetooth: %v", r)
	}
	if r := get(""); r["supported"] != false {
		t.Fatalf("a build without Bluetooth says it has it: %v", r)
	}
}

// The hardware page sends reports to the Polycade keyboard and to nothing else.
func TestHardwareSendsOnlyToTheKeyboard(t *testing.T) {
	a := &App{dir: t.TempDir()}
	get := func(q string) map[string]any {
		w := httptest.NewRecorder()
		a.hHardware(w, httptest.NewRequest("GET", "/api/hardware?"+q, nil))
		var r map[string]any
		json.Unmarshal(w.Body.Bytes(), &r)
		return r
	}
	for _, q := range []string{"send=vid_046d%26pid_c52b%26mi_01&hex=0102", "send=" + polycadeKB + "%26mi_01%26col05&hex=zz", "send=" + polycadeKB + "%26mi_01%26col05&hex="} {
		if r := get(q); r["ok"] != false || !strings.Contains(r["error"].(string), "only sent to the Polycade keyboard") {
			t.Errorf("%s: %v", q, r)
		}
	}
	if !guarded["/api/hardware"] || !guarded["/api/lights"] {
		t.Error("the lights and hardware pages are open while Jollycade is locked")
	}
	if r := get(""); r["ok"] != true {
		t.Errorf("the listing: %v", r)
	}
}
