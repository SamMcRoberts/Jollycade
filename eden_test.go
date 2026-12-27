package main

import (
	"strings"
	"testing"
)

// The GUIDs are checked against ones SDL itself publishes for these devices on Windows
// (its controller database lists an XInput pad as 03000000 5e04 0000 8e02 0000 0000 7801
// and a Switch Pro Controller on HIDAPI as 03000000 7e05 0000 0920 0000 0000 6803).
func TestSDLGUIDs(t *testing.T) {
	panel := xinputPad{Vendor: 0x045e, Product: 0x028e, SubType: 1, Ex: true}
	if got, want := xinputGUID(0, panel), "030000005e0400008e02000000007801"; got != want {
		t.Errorf("XInput pad: %s, want %s", got, want)
	}
	panel.Version = 0x0114
	if got, want := xinputGUID(3, panel), "030000005e0400008e02000014017801"; got != want {
		t.Errorf("XInput pad with a version: %s, want %s", got, want)
	}
	// the Xbox 360 wireless receiver reports no product: SDL fills in its own
	if got, want := xinputGUID(0, xinputPad{Vendor: 0x045e, SubType: 1, Wireless: true, Ex: true}), "030000005e040000a102000000007801"; got != want {
		t.Errorf("wireless 360 pad: %s, want %s", got, want)
	}
	// without XInputGetCapabilitiesEx SDL has no numbers and uses the start of its name
	if got, want := xinputGUID(1, xinputPad{SubType: 1}), "0300000058496e70757420436f007801"; got != want {
		t.Errorf("XInput pad without numbers: %s, want %s", got, want)
	}
	if got, want := switchProGUID(hidPad{Vendor: 0x057e, Product: 0x2009, Bluetooth: true}), "030000007e0500000920000000006803"; got != want {
		t.Errorf("Switch Pro Controller: %s, want %s", got, want)
	}
	if got, want := switchProGUID(hidPad{Vendor: 0x057e, Product: 0x2009, Version: 0x0210}), "030000007e0500000920000010026803"; got != want {
		t.Errorf("Switch Pro Controller with a version: %s, want %s", got, want)
	}
}

// A two-panel cabinet with an Xbox pad and a Switch Pro Controller: the Pro Controller is
// player 1, the Xbox pad player 2, then the panels, which share a GUID and differ by port.
func TestEdenPads(t *testing.T) {
	info := func(slot int) (xinputPad, bool) {
		if slot == 2 {
			return xinputPad{Vendor: 0x045e, Product: 0x02ff, SubType: 1, Ex: true}, true
		}
		return xinputPad{Vendor: 0x045e, Product: 0x028e, SubType: 1, Ex: true}, true
	}
	pro := hidPad{Vendor: 0x057e, Product: 0x2009}
	got := edenPads([]hidPad{pro}, []int{0, 1, 2}, info)
	want := []edenPad{
		{GUID: "030000007e0500000920000000006803", Port: 0, HID: true, Motion: true},
		{GUID: "030000005e040000ff02000000007801", Port: 0},
		{GUID: "030000005e0400008e02000000007801", Port: 0},
		{GUID: "030000005e0400008e02000000007801", Port: 1},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d pads, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("player %d: %+v, want %+v", i+1, got[i], want[i])
		}
	}
	if pads := edenPads(nil, []int{0, 1}, info); len(pads) != 2 || pads[0].Port != 0 || pads[1].Port != 1 {
		t.Errorf("two panels alone: %+v", pads)
	}
}

const edenIni = "[Controls]\r\n" +
	"enable_raw_input\\default=true\r\nenable_raw_input=false\r\n" +
	"player_0_type\\default=true\r\nplayer_0_type=0\r\n" +
	"player_0_connected\\default=true\r\nplayer_0_connected=true\r\n" +
	"player_1_connected\\default=true\r\nplayer_1_connected=false\r\n" +
	"player_0_button_a\\default=false\r\nplayer_0_button_a=\"engine:keyboard,code:4,toggle:0\"\r\n" +
	"player_0_lstick\\default=false\r\nplayer_0_lstick=\"engine:analog_from_button,up:engine$0keyboard$1code$082$1toggle$00\"\r\n" +
	"debug_pad_button_a\\default=false\r\ndebug_pad_button_a=\"engine:keyboard,code:4,toggle:0\"\r\n" +
	"\r\n[Core]\r\nuse_multi_core\\default=true\r\nuse_multi_core=true\r\n\r\n"

func iniValue(t *testing.T, text, key string) string {
	t.Helper()
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if k, v, ok := strings.Cut(l, "="); ok && k == key {
			return v
		}
	}
	t.Errorf("no %s in the settings", key)
	return ""
}

func TestEdenControls(t *testing.T) {
	pro := edenPad{GUID: "030000007e0500000920000000006803", HID: true, Motion: true}
	xbox := edenPad{GUID: "030000005e0400008e02000000007801", Port: 1}
	now := edenControls(edenIni, []edenPad{pro, xbox})

	for key, want := range map[string]string{
		// the right face button is the Switch's A on both layouts
		"player_0_button_a":           `"engine:sdl,port:0,guid:030000007e0500000920000000006803,button:1"`,
		"player_0_button_a\\default":  "false",
		"player_0_button_zl":          `"engine:sdl,port:0,guid:030000007e0500000920000000006803,axis:4,threshold:0.5,invert:+"`,
		"player_0_button_dup":         `"engine:sdl,port:0,guid:030000007e0500000920000000006803,button:11"`,
		"player_0_button_home":        `"engine:sdl,port:0,guid:030000007e0500000920000000006803,button:5"`,
		"player_0_button_screenshot":  `"engine:sdl,port:0,guid:030000007e0500000920000000006803,button:15"`,
		"player_0_rstick":             `"engine:sdl,port:0,guid:030000007e0500000920000000006803,axis_x:2,axis_y:3,offset_x:0.000000,offset_y:0.000000,invert_x:+,invert_y:+"`,
		"player_0_motionleft":         `"engine:sdl,motion:0,port:0,guid:030000007e0500000920000000006803"`,
		"player_0_connected":          "true",
		"player_0_type\\default":      "false",
		"player_1_connected":          "true",
		"player_1_connected\\default": "false",
		"player_1_button_a":           `"engine:sdl,port:1,guid:030000005e0400008e02000000007801,button:1"`,
		"player_1_button_y":           `"engine:sdl,port:1,guid:030000005e0400008e02000000007801,button:2"`,
		"player_1_button_plus":        `"engine:sdl,port:1,guid:030000005e0400008e02000000007801,button:7"`,
		"player_1_button_zr":          `"engine:sdl,port:1,guid:030000005e0400008e02000000007801,axis:5,threshold:0.5,invert:+"`,
		"player_1_button_dleft":       `"engine:sdl,port:1,guid:030000005e0400008e02000000007801,hat:0,direction:left"`,
		"player_1_button_screenshot":  `"[empty]"`,
		"player_1_rstick":             `"engine:sdl,port:1,guid:030000005e0400008e02000000007801,axis_x:3,axis_y:4,offset_x:0.000000,offset_y:0.000000,invert_x:+,invert_y:+"`,
		"player_1_motionright":        `"[empty]"`,
		"player_2_connected":          "false",
		"player_7_connected":          "false",
		"enable_raw_input\\default":   "false",
		"enable_procon_driver":        "false",
		"debug_pad_button_a":          `"engine:keyboard,code:4,toggle:0"`, // not Jollycade's to change
		"use_multi_core":              "true",
	} {
		if got := iniValue(t, now, key); got != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}
	if strings.Count(now, "\r\n") != strings.Count(now, "\n") {
		t.Error("line endings were mixed")
	}
	if strings.Count(now, "player_0_button_a=") != 1 || strings.Count(now, "[Controls]") != 1 {
		t.Error("a setting or the section was written twice")
	}
	if !strings.Contains(now, "\r\n\r\n[Core]\r\nuse_multi_core\\default=true\r\nuse_multi_core=true\r\n") {
		t.Errorf("the section after [Controls] was disturbed:\n%s", now[len(now)-200:])
	}
	if again := edenControls(now, []edenPad{pro, xbox}); again != now {
		t.Error("writing the same controllers twice changed the file")
	}
	if edenControls(edenIni, nil) != edenIni {
		t.Error("with no controller the file must be left alone")
	}
	// Eden that has never run has no settings file
	fresh := edenControls("", []edenPad{xbox})
	if !strings.HasPrefix(fresh, "[Controls]\n") || iniValue(t, fresh, "player_0_button_b") != `"engine:sdl,port:1,guid:030000005e0400008e02000000007801,button:0"` {
		t.Errorf("fresh settings:\n%.300s", fresh)
	}
	// a pad that has gone: its player is switched off again
	one := edenControls(now, []edenPad{xbox})
	if iniValue(t, one, "player_1_connected") != "false" || !strings.Contains(iniValue(t, one, "player_0_button_a"), "5e04") {
		t.Error("going from two controllers to one left the second player on")
	}
}

func TestSwitchReport(t *testing.T) {
	// simple report: A and ZL held, Home, hat up-right, left stick pushed left
	st, ok := switchReport([]byte{0x3F, 0x02 | 0x40, 0x10, 0x01, 0x00, 0x10, 0x00, 0x80, 0x00, 0x80, 0x00, 0x80})
	if !ok || !st.On || st.Buttons != xA|xGuide|xUp|xRight || st.LT != 255 || st.RT != 0 || st.LX > -18000 || st.LY != 0 {
		t.Errorf("simple report: %+v %v", st, ok)
	}
	// simple report: stick up is a smaller number
	if st, _ := switchReport([]byte{0x3F, 0, 0, 8, 0x00, 0x80, 0x00, 0x00, 0, 0x80, 0, 0x80}); st.LY < 18000 || st.Buttons != 0 {
		t.Errorf("simple report, stick up: %+v", st)
	}
	// full report: B, Plus, d-pad down and L, left stick up
	full := []byte{0x30, 7, 0x8E, 0x04, 0x02, 0x01 | 0x40, 0x00, 0x08 | 0xF0, 0xE0, 0x00, 0x08, 0x80, 0}
	st, ok = switchReport(full)
	if !ok || st.Buttons != xB|xStart|xDown|xLB || st.LY < 18000 || st.LX != 0 {
		t.Errorf("full report: %+v %v", st, ok)
	}
	// full report: A, X, Y, R, ZR, Minus, Home and both stick clicks
	st, _ = switchReport([]byte{0x30, 8, 0x8E, 0x08 | 0x02 | 0x01 | 0x40 | 0x80, 0x01 | 0x10 | 0x04 | 0x08, 0, 0x00, 0x08, 0x80, 0x00, 0x08, 0x80, 0})
	if st.Buttons != xA|xX|xY|xRB|xBack|xGuide|xL3|xR3 || st.RT != 255 || st.LT != 0 {
		t.Errorf("full report, right side: %+v", st)
	}
	for _, b := range [][]byte{nil, {0x81, 1, 2, 3}, {0x3F, 1}, {0x30, 1, 2}} {
		if _, ok := switchReport(b); ok {
			t.Errorf("%x was taken for a button report", b)
		}
	}
	p := switchLights(0x13, 0x01, 49)
	if len(p) != 49 || p[0] != 0x01 || p[1] != 0x03 || p[10] != 0x30 || p[11] != 0x01 || p[3] != 0x01 || p[4] != 0x40 || p[12] != 0 {
		t.Errorf("player light report: %x", p)
	}
}

func TestEdenTune(t *testing.T) {
	ini := "[Renderer]\r\nresolution_setup\\default=true\r\nresolution_setup=3\r\nscaling_filter\\default=false\r\nscaling_filter=1\r\n" +
		"gpu_accuracy\\default=true\r\ngpu_accuracy=1\r\nuse_asynchronous_shaders\\default=true\r\nuse_asynchronous_shaders=false\r\nuse_vsync\\default=true\r\nuse_vsync=2\r\n"
	fast := edenTune(ini, 2)
	for key, want := range map[string]string{
		"use_asynchronous_shaders": "true", "use_asynchronous_shaders\\default": "false",
		"gpu_accuracy": "0", "resolution_setup": "2", "resolution_setup\\default": "false", "scaling_filter": "6",
		"use_vsync": "2", "use_vsync\\default": "true",
	} {
		if got := iniValue(t, fast, key); got != want {
			t.Errorf("fast: %s = %s, want %s", key, got, want)
		}
	}
	if edenTune(fast, 2) != fast {
		t.Error("the same level twice changed the file")
	}
	sharp := edenTune(fast, 4) // the owner turns it up: the level's settings replace the last level's
	if iniValue(t, sharp, "resolution_setup") != "6" || iniValue(t, sharp, "scaling_filter") != "1" || iniValue(t, sharp, "gpu_accuracy") != "1" {
		t.Errorf("sharp after fast:\n%s", sharp)
	}
	if iniValue(t, edenTune(ini, 1), "resolution_setup") != "1" {
		t.Error("fastest is half resolution")
	}
	if edenTune("", 2) != "" || edenTune("[Renderer]\n", 2) != "[Renderer]\n" || edenTune(ini, 0) != ini {
		t.Error("a file without the settings, or no level, must leave the file alone")
	}
}

// The level auto picks: by whether the graphics are built into the processor, how much
// memory a graphics card has, and how many threads the processor runs.
func TestAutoDetail(t *testing.T) {
	for _, c := range []struct {
		h    hardware
		want int
	}{
		{hardware{"AMD Ryzen 7 5800U", 16, "AMD Radeon(TM) Graphics", 512 << 20}, 2}, // the first cabinet
		{hardware{"Intel N100", 4, "Intel(R) UHD Graphics", 128 << 20}, 1},
		{hardware{"Intel Core i5-1240P", 16, "Intel(R) Iris(R) Xe Graphics", 1 << 30}, 2},
		{hardware{"AMD Ryzen 5 5600", 12, "NVIDIA GeForce GTX 1650", 4 << 30}, 3},
		{hardware{"Intel Core i9-13900HX", 32, "NVIDIA GeForce RTX 4080 Laptop GPU", 12 << 30}, 4},
		{hardware{"Intel Core i3-10100", 4, "AMD Radeon RX 6600", 8 << 30}, 3},
		{hardware{"AMD Ryzen 7 8700G", 16, "AMD Radeon(TM) Graphics", 4 << 30}, 2}, // built in, however much memory it was lent
		{hardware{"unknown", 8, "", 0}, 2},
	} {
		if got := autoDetail(c.h); got != c.want {
			t.Errorf("%s with %s: %s, want %s", c.h.CPU, c.h.GPU, detailNames[got], detailNames[c.want])
		}
	}
	defer detailPref.Store(0)
	if !setDetail("sharp") || detailLevel() != 4 || detailLabel() != "sharp" || setDetail("ludicrous") || detailLevel() != 4 {
		t.Error("a chosen level must hold, and an unknown name must change nothing")
	}
	if !setDetail("auto") || !strings.HasPrefix(detailLabel(), "auto (") {
		t.Errorf("auto: %s", detailLabel())
	}
}
