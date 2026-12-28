package main

// A Nintendo Switch Pro Controller, read by Jollycade itself. It is not an XInput pad, so
// Windows' controller numbers never include it and nothing in padWatcher sees it. Its
// reports are read straight from Windows' HID layer and turned into the same shape an
// XInput pad has, so the menus, the pause menu and the Home button work from it like
// any other pad, also while a game is in front.
//
// The layouts are the ones in SDL 2's hidapi/SDL_hidapi_switch.c. By Bluetooth the pad
// starts in its simple mode (report 0x3F). A program that takes it over, as Eden does
// through SDL, switches it to full reports (0x30), and other readers then get those, so
// both are read. Over USB the pad says nothing until it has been through a handshake,
// which is not done here: plugged in by cable it is silent for Jollycade.
//
// Face buttons go by their labels, as on a Switch: A is OK, B is Back, X and Y do what
// the panel's X and Y do.

const (
	xUp, xDown, xLeft, xRight = 0x0001, 0x0002, 0x0004, 0x0008
	xStart, xBack             = 0x0010, 0x0020
	xL3, xR3                  = 0x0040, 0x0080
	xLB, xRB                  = 0x0100, 0x0200
	xGuide                    = 0x0400
	xA, xB, xX, xY            = 0x1000, 0x2000, 0x4000, 0x8000
)

func clamp16(v int) int16 {
	if v > 32767 {
		return 32767
	}
	if v < -32768 {
		return -32768
	}
	return int16(v)
}

func bits(v byte, pairs ...uint16) (out uint16) {
	for i := 0; i+1 < len(pairs); i += 2 {
		if v&byte(pairs[i]) != 0 {
			out |= pairs[i+1]
		}
	}
	return
}

// switchReport reads one input report, report number first. ok is false for a report
// that carries no buttons.
func switchReport(b []byte) (st padState, ok bool) {
	if len(b) == 0 {
		return st, false
	}
	switch b[0] {
	case 0x3F: // simple: two button bytes, a hat, four 16-bit axes centred on 0x8000, down and right positive
		if len(b) < 12 {
			return st, false
		}
		st.Buttons = bits(b[1], 0x01, xB, 0x02, xA, 0x04, xY, 0x08, xX, 0x10, xLB, 0x20, xRB) |
			bits(b[2], 0x01, xBack, 0x02, xStart, 0x04, xL3, 0x08, xR3, 0x10, xGuide)
		if b[1]&0x40 != 0 {
			st.LT = 255
		}
		if b[1]&0x80 != 0 {
			st.RT = 255
		}
		switch b[3] {
		case 0:
			st.Buttons |= xUp
		case 1:
			st.Buttons |= xUp | xRight
		case 2:
			st.Buttons |= xRight
		case 3:
			st.Buttons |= xRight | xDown
		case 4:
			st.Buttons |= xDown
		case 5:
			st.Buttons |= xDown | xLeft
		case 6:
			st.Buttons |= xLeft
		case 7:
			st.Buttons |= xLeft | xUp
		}
		st.LX = clamp16(int(uint16(b[4])|uint16(b[5])<<8) - 0x8000)
		st.LY = clamp16(0x8000 - int(uint16(b[6])|uint16(b[7])<<8))
	case 0x21, 0x30, 0x31: // full: a counter, battery, three button bytes, two sticks of 12 bits an axis, up and right larger
		if len(b) < 12 {
			return st, false
		}
		st.Buttons = bits(b[3], 0x01, xY, 0x02, xX, 0x04, xB, 0x08, xA, 0x40, xRB) |
			bits(b[4], 0x01, xBack, 0x02, xStart, 0x04, xR3, 0x08, xL3, 0x10, xGuide) |
			bits(b[5], 0x01, xDown, 0x02, xUp, 0x04, xRight, 0x08, xLeft, 0x40, xLB)
		if b[5]&0x80 != 0 {
			st.LT = 255
		}
		if b[3]&0x80 != 0 {
			st.RT = 255
		}
		x := int(b[6]) | int(b[7]&0x0F)<<8
		y := int(b[7]>>4) | int(b[8])<<4
		st.LX, st.LY = clamp16((x-2048)*16), clamp16((y-2048)*16)
	default:
		return st, false
	}
	st.On = true
	return st, true
}

// switchLights is the output report that sets the four player lights (bit 0 is the
// first). Until a host sets them the pad keeps its lights sweeping, as while pairing.
// size is the pad's output report length: 49 bytes by Bluetooth.
// padMax is how many pads padWatcher follows: XInput's four, then pads read here.
const padMax = 8

// padSlot gives the pad at path its place among the pads read outside XInput: the place it
// has, else the first place whose pad has gone, else a new one at the end. A pad that is
// connected keeps its place, so its player number does not move while it is in use. Places
// are handed on because only padMax-4 of them are read: a cabinet that has seen that many
// pads come and go (other USB ports, a pad paired again under a new path) would otherwise
// never read another until it was restarted.
func padSlot(ord []string, live func(path string) bool, path string) ([]string, int) {
	for i, p := range ord {
		if p == path {
			return ord, i
		}
	}
	for i, p := range ord {
		if !live(p) {
			ord[i] = path
			return ord, i
		}
	}
	return append(ord, path), len(ord)
}

func switchLights(counter, lights byte, size int) []byte {
	if size < 12 {
		size = 49
	}
	p := make([]byte, size)
	p[0] = 0x01 // rumble and subcommand
	p[1] = counter & 0x0F
	copy(p[2:], []byte{0x00, 0x01, 0x40, 0x40, 0x00, 0x01, 0x40, 0x40}) // both motors at rest
	p[10] = 0x30                                                        // set player lights
	p[11] = lights
	return p
}
