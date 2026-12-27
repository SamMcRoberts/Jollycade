package main

// Eden's controllers. Its command-line program has no controller setup of its own: it
// reads bindings from [Controls] in user\config\sdl2-config.ini and falls back to the
// keyboard. Jollycade writes that section before each start for the controllers connected
// at that moment.
//
// Eden reads pads through SDL 2 (2.33 in v0.2.1) and names each one by its SDL GUID with
// the name checksum zeroed, plus a port: the count of pads with the same GUID opened
// before it (src/input_common/drivers/sdl_driver.cpp, GetGUID and InitJoystick). A binding
// whose GUID no pad has is silently dead, so the GUID has to be made exactly as SDL makes
// it. With Eden's SDL hints (raw input off, HIDAPI off for Xbox, on for Switch pads):
//
//   - an XInput pad (Xbox pads, the cabinet's panels) comes through SDL's XInput driver:
//     USB bus, the vendor, product and version XInputGetCapabilitiesEx reports, 'x', the
//     XInput subtype (SDL's windows/SDL_xinputjoystick.c).
//   - a Switch Pro Controller comes through SDL's HIDAPI driver, by USB or Bluetooth:
//     USB bus either way, the HID vendor, product and version, 'h', and 3 for "Pro
//     Controller" (hidapi/SDL_hidapijoystick.c, SDL_hidapi_switch.c).
//
// Bindings are raw joystick buttons and axes, not SDL's named ones. Eden asks SDL which
// raw button each named one is, so the two layouts below are SDL's own tables: the
// "xinput" line of SDL_gamecontrollerdb.h and SDL_CreateMappingForHIDAPIController.
// Buttons go by position (Eden sets SDL_GAMECONTROLLER_USE_BUTTON_LABELS to 0): the right
// face button is the Switch's A on every pad.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// sdlGUID is a joystick GUID as SDL_CreateJoystickGUID lays it out, with the name
// checksum left at zero as Eden wants it, in Eden's text form. With no vendor number SDL
// puts the start of the name where the numbers would go.
func sdlGUID(bus, vendor, product, version uint16, name string, sig, data byte) string {
	var g [16]byte
	g[0], g[1] = byte(bus), byte(bus>>8)
	if vendor != 0 {
		g[4], g[5] = byte(vendor), byte(vendor>>8)
		g[8], g[9] = byte(product), byte(product>>8)
		g[12], g[13] = byte(version), byte(version>>8)
	} else {
		copy(g[4:13], name) // SDL_strlcpy into ten bytes: nine characters and the terminator
	}
	g[14], g[15] = sig, data
	return fmt.Sprintf("%x", g[:])
}

// xinputPad is what Windows says about one XInput slot.
type xinputPad struct {
	Vendor, Product, Version uint16
	SubType                  byte // 1 is an ordinary gamepad
	Wireless                 bool
	Ex                       bool // the numbers came from XInputGetCapabilitiesEx; false: only the subtype is known
}

var xinputNames = map[byte]string{1: "Controller", 2: "Wheel", 3: "ArcadeStick", 4: "FlightStick", 5: "DancePad", 6: "Guitar", 7: "Guitar", 11: "Guitar", 8: "DrumKit", 19: "ArcadePad"}

// xinputGUID is SDL's GUID for the XInput pad in a slot.
func xinputGUID(slot int, p xinputPad) string {
	if p.Ex && p.Product == 0 && p.Wireless { // SDL's fix-up for the Xbox 360 wireless receiver
		p.Vendor, p.Product = 0x045e, 0x02a1
	}
	if !p.Ex {
		p.Vendor, p.Product, p.Version = 0, 0, 0
	}
	kind := xinputNames[p.SubType]
	if kind == "" {
		kind = "Device"
	}
	return sdlGUID(3, p.Vendor, p.Product, p.Version, fmt.Sprintf("XInput %s #%d", kind, slot+1), 'x', p.SubType)
}

// hidPad is a game controller that is not an XInput pad, as Windows' HID layer lists it.
type hidPad struct {
	Path                     string
	Vendor, Product, Version uint16
	Bluetooth                bool
}

const (
	nintendoVendor   = 0x057e
	switchProProduct = 0x2009
)

// A Switch Pro Controller in SDL's HIDAPI driver: always the USB bus (SDL 2 cannot tell
// Bluetooth there), and 3 is the driver's number for a Pro Controller.
func switchProGUID(p hidPad) string {
	return sdlGUID(3, p.Vendor, p.Product, p.Version, "", 'h', 3)
}

// edenPad is one controller in Eden's terms.
type edenPad struct {
	GUID   string
	Port   int
	HID    bool // SDL's HIDAPI layout; false: its XInput layout
	Motion bool
}

// HID pads seen since Jollycade started. A Bluetooth pad that has dropped its link comes
// back at a button press, by which time Eden has already read its settings, so a pad seen
// earlier keeps its place.
var (
	seenHIDMu sync.Mutex
	seenHID   []hidPad
)

func rememberHID(now []hidPad) []hidPad {
	seenHIDMu.Lock()
	defer seenHIDMu.Unlock()
	for _, p := range now {
		known := false
		for i, q := range seenHID {
			if q.Vendor == p.Vendor && q.Product == p.Product && q.Version == p.Version {
				seenHID[i], known = p, true
			}
		}
		if !known {
			seenHID = append(seenHID, p)
		}
	}
	return append([]hidPad(nil), seenHID...)
}

// edenPads lists the controllers for Eden in player order: gamepads that are not XInput
// first, then XInput pads in the order every standalone emulator uses (padOrder).
func edenPads(hid []hidPad, on []int, info func(int) (xinputPad, bool)) (out []edenPad) {
	ports := map[string]int{}
	add := func(guid string, isHID, motion bool) {
		out = append(out, edenPad{GUID: guid, Port: ports[guid], HID: isHID, Motion: motion})
		ports[guid]++
	}
	for _, p := range hid {
		if p.Vendor == nintendoVendor && p.Product == switchProProduct {
			add(switchProGUID(p), true, true)
		}
	}
	// Ports count pads of one GUID in SDL's order, which for XInput is the slot number,
	// so they are numbered in slot order before the players are put in theirs.
	type slotPad struct {
		guid string
		port int
	}
	bySlot := map[int]slotPad{}
	for _, slot := range on { // ascending
		p, ok := info(slot)
		if !ok {
			continue
		}
		g := xinputGUID(slot, p)
		bySlot[slot] = slotPad{g, ports[g]}
		ports[g]++
	}
	for _, slot := range padOrder(on) {
		if sp, ok := bySlot[slot]; ok {
			out = append(out, edenPad{GUID: sp.guid, Port: sp.port})
		}
	}
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

// Eden's button names with SDL's named button for each (GetDefaultButtonBinding), and the
// raw button, hat or axis SDL gives that name in its two layouts. "" is not there.
var edenButtons = []struct{ key, xinput, hid string }{
	{"a", "b1", "b1"}, {"b", "b0", "b0"}, {"x", "b3", "b3"}, {"y", "b2", "b2"},
	{"lstick", "b8", "b7"}, {"rstick", "b9", "b8"},
	{"l", "b4", "b9"}, {"r", "b5", "b10"},
	{"zl", "a2", "a4"}, {"zr", "a5", "a5"},
	{"plus", "b7", "b6"}, {"minus", "b6", "b4"},
	{"dleft", "h8", "b13"}, {"dup", "h1", "b11"}, {"dright", "h2", "b14"}, {"ddown", "h4", "b12"},
	{"slleft", "b4", "b9"}, {"srleft", "b5", "b10"},
	{"home", "b10", "b5"}, {"screenshot", "", "b15"},
	{"slright", "b4", "b9"}, {"srright", "b5", "b10"},
}

var edenHats = map[string]string{"h1": "up", "h2": "right", "h4": "down", "h8": "left"}

// edenBind is one binding in Eden's text form (the Build...ParamPackage functions of
// sdl_driver.cpp).
func edenBind(p edenPad, raw string) string {
	if raw == "" {
		return "[empty]"
	}
	head := fmt.Sprintf("engine:sdl,port:%d,guid:%s,", p.Port, p.GUID)
	switch raw[0] {
	case 'b':
		return head + "button:" + raw[1:]
	case 'a':
		return head + "axis:" + raw[1:] + ",threshold:0.5,invert:+"
	default:
		return head + "hat:0,direction:" + edenHats[raw]
	}
}

func edenStick(p edenPad, x, y int) string {
	return fmt.Sprintf("engine:sdl,port:%d,guid:%s,axis_x:%d,axis_y:%d,offset_x:0.000000,offset_y:0.000000,invert_x:+,invert_y:+", p.Port, p.GUID, x, y)
}

// edenControls brings [Controls] of Eden's settings to the controllers given: one per
// player, in order, each as a Pro Controller. Everything else in the file is kept. With
// no controller it changes nothing, which leaves Eden on its keyboard bindings.
//
// Each setting has a companion line, name\default: while that says true Eden ignores the
// value and uses its built-in one, so every value written gets name\default=false.
func edenControls(text string, pads []edenPad) string {
	if len(pads) == 0 {
		return text
	}
	var keys []string
	want := map[string]string{}
	set := func(k, v string) {
		keys = append(keys, k+`\default`, k)
		want[k+`\default`], want[k] = "false", v
	}
	q := func(s string) string { return `"` + s + `"` }
	// The GUIDs above are what SDL makes with these two at Eden's own defaults.
	set("enable_raw_input", "false")
	set("enable_procon_driver", "false")
	for i := 0; i < 8; i++ {
		pre := fmt.Sprintf("player_%d_", i)
		if i >= len(pads) {
			set(pre+"connected", "false")
			continue
		}
		p := pads[i]
		set(pre+"type", "0") // Pro Controller
		set(pre+"connected", "true")
		for _, b := range edenButtons {
			raw := b.xinput
			if p.HID {
				raw = b.hid
			}
			set(pre+"button_"+b.key, q(edenBind(p, raw)))
		}
		if p.HID {
			set(pre+"lstick", q(edenStick(p, 0, 1)))
			set(pre+"rstick", q(edenStick(p, 2, 3)))
		} else {
			set(pre+"lstick", q(edenStick(p, 0, 1)))
			set(pre+"rstick", q(edenStick(p, 3, 4)))
		}
		motion := "[empty]"
		if p.Motion {
			motion = fmt.Sprintf("engine:sdl,motion:0,port:%d,guid:%s", p.Port, p.GUID)
		}
		set(pre+"motionleft", q(motion))
		set(pre+"motionright", q(motion))
	}

	nl := "\n"
	if strings.Contains(text, "\r\n") {
		nl = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var out []string
	done := map[string]bool{}
	rest := func() { // the wanted settings the section did not have
		for _, k := range keys {
			if !done[k] {
				done[k] = true
				out = append(out, k+"="+want[k])
			}
		}
	}
	in, found := false, false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			if in {
				for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
					out = out[:len(out)-1]
				}
				rest()
				out = append(out, "")
			}
			in = strings.EqualFold(t, "[Controls]")
			found = found || in
		} else if in {
			if k, _, ok := strings.Cut(t, "="); ok {
				k = strings.TrimSpace(k)
				if v, mine := want[k]; mine {
					if !done[k] {
						done[k] = true
						out = append(out, k+"="+v)
					}
					continue
				}
			}
		}
		out = append(out, l)
	}
	if in {
		for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
			out = out[:len(out)-1]
		}
		rest()
		out = append(out, "")
	}
	if !found {
		for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
			out = out[:len(out)-1]
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, "[Controls]")
		rest()
		out = append(out, "")
	}
	return strings.Join(out, nl)
}

// edenDetail is what each Game Detail level means in Eden, by Eden v0.2.1's names and
// numbers (src/common/settings.h, settings_enums.h). Shaders are built in the background
// at every level: an effect shows a moment late, where Eden's default stops the game for
// each new one, a hitch at every new effect (333 of them in the first 85 seconds of one
// game on a cabinet).
var edenDetail = [5][][2]string{
	1: {{"use_asynchronous_shaders", "true"}, {"gpu_accuracy", "0"}, {"resolution_setup", "1"}, {"scaling_filter", "6"}}, // half resolution, scaled up with FSR
	2: {{"use_asynchronous_shaders", "true"}, {"gpu_accuracy", "0"}, {"resolution_setup", "2"}, {"scaling_filter", "6"}}, // three quarters
	3: {{"use_asynchronous_shaders", "true"}, {"gpu_accuracy", "1"}, {"resolution_setup", "3"}, {"scaling_filter", "1"}}, // the Switch's own resolution
	4: {{"use_asynchronous_shaders", "true"}, {"gpu_accuracy", "1"}, {"resolution_setup", "6"}, {"scaling_filter", "1"}}, // twice that
}

// edenTune writes a Game Detail level into Eden's settings. A settings file Eden has not
// written yet has none of these lines and is left as it is: Eden writes them all on its
// first run, and the level goes in from the second.
func edenTune(text string, level int) string {
	if level < 1 || level > 4 {
		return text
	}
	nl := "\n"
	if strings.Contains(text, "\r\n") {
		nl = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for _, kv := range edenDetail[level] {
		for i := 0; i+1 < len(lines); i++ {
			if strings.HasPrefix(lines[i], kv[0]+`\default=`) && strings.HasPrefix(lines[i+1], kv[0]+"=") {
				lines[i], lines[i+1] = kv[0]+`\default=false`, kv[0]+"="+kv[1]
				break
			}
		}
	}
	return strings.Join(lines, nl)
}

func edenConfig(dir string) string { return filepath.Join(dir, "user", "config", "sdl2-config.ini") }

// edenPrepare writes the controllers and the Game Detail level into Eden's settings before
// a game starts.
func edenPrepare(home, dir string, g *Game) error {
	if g == nil {
		return nil
	}
	pads := edenPads(rememberHID(hidPads()), padSlots(), xinputInfo)
	for i, p := range pads {
		logf("eden: player %d is %s port %d", i+1, p.GUID, p.Port)
	}
	if len(pads) == 0 {
		logf("eden: no controller connected, its keyboard bindings are left as they are")
	}
	ini := edenConfig(dir)
	old, _ := os.ReadFile(ini)
	level := detailLevel()
	logf("eden: game detail %s", detailNames[level])
	now := edenTune(edenControls(string(old), pads), level)
	if now == string(old) {
		return nil
	}
	os.MkdirAll(filepath.Dir(ini), 0o755)
	return writeFileAtomic(ini, []byte(now))
}
