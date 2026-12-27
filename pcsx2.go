package main

// PCSX2 beyond starting it: its settings file (controllers, the PINE port) and save
// states, which go through PINE, PCSX2's own command port.

import (
	"archive/zip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// pineAddr is where PCSX2 listens once EmuCore/EnablePINE is on: this computer only, its
// default port. Replaced in tests.
var pineAddr = "127.0.0.1:28011"

// PCSX2 keeps ten state slots per game. The last is used as scratch: Jollycade's own
// slots are files of its own, as with RetroArch (see statePath).
const pcsx2Scratch = 9

// pine sends one PINE command with a one-byte argument (PINE.cpp: a length, the command,
// the argument; the answer is a length and a result, 0 for taken).
func pine(op, arg byte) error {
	c, err := net.DialTimeout("tcp", pineAddr, 2*time.Second)
	if err != nil {
		return errors.New("PCSX2 is not answering")
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(4 * time.Second))
	msg := make([]byte, 6)
	binary.LittleEndian.PutUint32(msg, 6)
	msg[4], msg[5] = op, arg
	if _, err := c.Write(msg); err != nil {
		return err
	}
	ans := make([]byte, 5)
	if _, err := io.ReadFull(c, ans); err != nil {
		return errors.New("PCSX2 did not answer")
	}
	if ans[4] != 0 {
		return errors.New("PCSX2 refused (no game is running in it yet)")
	}
	return nil
}

// pcsx2Save has PCSX2 write its scratch slot and returns that file once it has stopped
// growing. PCSX2 answers before it writes, and names the file after the disc.
func pcsx2Save(a *App, s *Session) (string, error) {
	dir := filepath.Join(filepath.Dir(s.cmd.Path), "sstates")
	started := time.Now().Add(-time.Second)
	if err := pine(9, pcsx2Scratch); err != nil {
		return "", err
	}
	last := int64(-1)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(150 * time.Millisecond) {
		p, size := "", int64(0)
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if !strings.HasSuffix(strings.ToLower(e.Name()), fmt.Sprintf(".%02d.p2s", pcsx2Scratch)) {
				continue
			}
			if info, err := e.Info(); err == nil && info.ModTime().After(started) && info.Size() > 0 {
				p, size = filepath.Join(dir, e.Name()), info.Size()
			}
		}
		if p != "" && size == last {
			return p, nil
		}
		last = size
	}
	return "", errors.New("PCSX2 did not write the save state")
}

// pcsx2Load has PCSX2 read its scratch slot, which the caller has just filled.
func pcsx2Load(a *App, s *Session) error { return pine(0xA, pcsx2Scratch) }

// pcsx2Thumb takes the picture PCSX2 puts inside every save state.
func pcsx2Thumb(state, png string) error {
	z, err := zip.OpenReader(state)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		if strings.EqualFold(f.Name, "Screenshot.png") && f.UncompressedSize64 < 16<<20 {
			r, err := f.Open()
			if err != nil {
				return err
			}
			defer r.Close()
			b, err := io.ReadAll(io.LimitReader(r, 16<<20))
			if err != nil {
				return err
			}
			return writeFileAtomic(png, b)
		}
	}
	return errors.New("no picture in the save state")
}

// pcsx2WithState starts the game from a state file. PCSX2 is given a copy under its own
// folder with its own file ending.
func pcsx2WithState(dir, state string, args []string) ([]string, error) {
	p := filepath.Join(dir, "sstates", "jollycade-resume.p2s")
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := copyFile(state, p); err != nil {
		return nil, err
	}
	out := append([]string{}, args[:len(args)-2]...) // before the "--" and the disc
	return append(append(out, "-statefile", p), args[len(args)-2:]...), nil
}

// ---------- the settings file ----------

// iniSection replaces a whole [name] section of an ini text with body (lines, without the
// heading), or adds it at the end. Everything else is left byte for byte.
func iniSection(text, name, body string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var out []string
	in, done := false, false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			in = strings.EqualFold(t, "["+name+"]")
			if in {
				if !done {
					out = append(out, "["+name+"]")
					out = append(out, strings.Split(strings.TrimRight(body, "\n"), "\n")...)
					out = append(out, "")
					done = true
				}
				continue
			}
		}
		if !in {
			out = append(out, l)
		}
	}
	res := strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
	if !done {
		res += "\n[" + name + "]\n" + strings.TrimRight(body, "\n") + "\n"
	}
	return res
}

// iniSet sets one key in a section, adding the section or the key when missing.
func iniSet(text, section, key, value string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	in, at := false, -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			if in {
				break
			}
			in = strings.EqualFold(t, "["+section+"]")
			at = i
			continue
		}
		if in {
			if k, _, ok := strings.Cut(t, "="); ok && strings.EqualFold(strings.TrimSpace(k), key) {
				lines[i] = key + " = " + value
				return strings.Join(lines, "\n")
			}
			if t != "" {
				at = i
			}
		}
	}
	if !in {
		return strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n\n[" + section + "]\n" + key + " = " + value + "\n"
	}
	lines = append(lines[:at+1], append([]string{key + " = " + value}, lines[at+1:]...)...)
	return strings.Join(lines, "\n")
}

// pcsx2Pad is one PlayStation controller port's bindings: a DualShock 2 played from the
// given controllers in the standard layout (the bottom face button is Cross). Names are
// PCSX2 2.8's (Input/SDLInputSource.cpp, SIO/Pad/PadDualshock2.cpp). A key written more
// than once is a list: any of them.
func pcsx2Pad(pads ...int) string {
	binds := [][2]string{
		{"Up", "DPadUp"}, {"Right", "DPadRight"}, {"Down", "DPadDown"}, {"Left", "DPadLeft"},
		{"Triangle", "FaceNorth"}, {"Circle", "FaceEast"}, {"Cross", "FaceSouth"}, {"Square", "FaceWest"},
		{"Select", "Back"}, {"Start", "Start"},
		{"L1", "LeftShoulder"}, {"L2", "+LeftTrigger"}, {"R1", "RightShoulder"}, {"R2", "+RightTrigger"},
		{"L3", "LeftStick"}, {"R3", "RightStick"},
		{"LUp", "-LeftY"}, {"LRight", "+LeftX"}, {"LDown", "+LeftY"}, {"LLeft", "-LeftX"},
		{"RUp", "-RightY"}, {"RRight", "+RightX"}, {"RDown", "+RightY"}, {"RLeft", "-RightX"},
		{"LargeMotor", "LargeMotor"}, {"SmallMotor", "SmallMotor"},
	}
	var b strings.Builder
	b.WriteString("Type = DualShock2\n")
	for _, kv := range binds {
		for _, pad := range pads {
			fmt.Fprintf(&b, "%s = SDL-%d/%s\n", kv[0], pad, kv[1])
		}
	}
	return b.String()
}

// pcsx2Settings brings PCSX2's settings file to what a cabinet needs, keeping everything
// else in it: no first-run wizard or questions, the BIOS folder, the PINE port for save
// states, and the controllers. Controllers go by Windows' controller number, which
// PCSX2 calls SDL-0 to SDL-3: the first and third play as player 1, the second and fourth
// as player 2. On a two-panel cabinet that is panel 1 or the first gamepad plugged in
// for player 1, panel 2 or the second gamepad for player 2.
func pcsx2Settings(text, bios string) string {
	for _, kv := range [][3]string{
		{"UI", "SettingsVersion", "1"}, {"UI", "SetupWizardIncomplete", "false"}, {"UI", "ConfirmShutdown", "false"},
		{"UI", "StartFullscreen", "true"}, {"UI", "HideMouseCursor", "true"},
		{"AutoUpdater", "CheckAtStartup", "false"},
		{"Folders", "Bios", bios},
		{"EmuCore", "EnablePINE", "true"}, {"EmuCore", "PINESlot", "28011"},
		{"InputSources", "SDL", "true"}, {"InputSources", "XInput", "false"},
	} {
		text = iniSet(text, kv[0], kv[1], kv[2])
	}
	text = iniSection(text, "Pad1", pcsx2Pad(0, 2))
	return iniSection(text, "Pad2", pcsx2Pad(1, 3))
}
