package main

// The Polycade Yoke (the Star Wars style flight yoke) is a plain USB joystick, not an
// XInput controller, so the controller watcher does not see it. yokeActions turns its
// position and buttons into the same menu actions the control panel gives.

const yokeHID = "vid_32be&pid_2051&mi_00"
const yokeMame = "product_205132be" // the same numbers as MAME puts them in a joystick's id

const yokePush = 18000 // of 32767: the same push a controller's stick needs

// x and y run from -32768 to 32767, 0 is the middle, up and left are negative. Bit 0 of
// buttons is button 1. Up and down are reversed, as on an aircraft:
// y negative moves down the menu. Only the axis pushed furthest counts: a yoke rarely moves along just one.
func yokeActions(x, y int, buttons uint32) []string {
	var out []string
	ax, ay := x, y
	if ax < 0 {
		ax = -ax
	}
	if ay < 0 {
		ay = -ay
	}
	switch {
	case ax >= ay && ax > yokePush:
		if x < 0 {
			out = append(out, "left")
		} else {
			out = append(out, "right")
		}
	case ay > ax && ay > yokePush:
		if y < 0 {
			out = append(out, "down")
		} else {
			out = append(out, "up")
		}
	}
	if buttons&0b0011 != 0 {
		out = append(out, "ok")
	}
	if buttons&0b1100 != 0 {
		out = append(out, "back")
	}
	return out
}

// yokeScale maps a raw axis value onto -32768..32767.
func yokeScale(v, lo, hi int64) int {
	if hi <= lo {
		return 0
	}
	v = min(max(v, lo), hi)
	return int((v-lo)*65535/(hi-lo) - 32768)
}
