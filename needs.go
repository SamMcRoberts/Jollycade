package main

// What a system still needs from its owner before its games can start: a BIOS, system
// software or keys from their own console. Jollycade never downloads these. For each one
// it says which file, what that file is, and the folder it goes in, and opens the folder.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type need struct {
	File string `json:"file"` // the name the emulator looks for
	Alts string `json:"alts"` // other names it takes instead, in words; often empty
	What string `json:"what"` // what the file is and where it comes from
	Dir  string `json:"dir"`  // the folder to put it in
}

// What each system's BIOS is, for the systems whose name alone does not say.
var biosWhat = map[string]string{
	"naomi":         "The NAOMI arcade board's BIOS set, a zip named as MAME names it.",
	"atomiswave":    "The Atomiswave arcade board's BIOS set, a zip named as MAME names it.",
	"fds":           "The Famicom Disk System's BIOS, read from the disk drive unit.",
	"segacd":        "The Sega CD's BIOS. There is one for each region: use the one that matches your games (U for North America, E for Europe, J for Japan).",
	"neocd":         "The Neo Geo CD's BIOS. Any one of the console's versions will do.",
	"3do":           "A 3DO console's BIOS. Any one of these models will do.",
	"atarist":       "The Atari ST's operating system, TOS, saved as tos.img.",
	"coleco":        "The ColecoVision's built-in BIOS.",
	"intellivision": "The Intellivision's two built-in ROMs. Both are needed.",
	"odyssey":       "The Odyssey 2's built-in BIOS.",
	"apple2":        "The Apple IIe's built-in ROMs, a zip named as MAME names it. MAME's disk drive ROMs go beside it: a2diskiing.zip, d2fdc.zip and votrsc01a.zip.",
	"apple2gs":      "The Apple IIGS's built-in ROMs, a zip named as MAME names it.",
}

const biosOrigin = " It is a copy of the machine's own system ROM, from your own console. It is copyrighted, so Jollycade does not download it."

// setupNeeds lists what the system is missing, most important first. Empty: nothing.
func (a *App) setupNeeds(s *System) []need {
	out := []need{}
	if e := standalones[s.Emu]; e != nil {
		exe := a.standaloneExe(e)
		if !exists(exe) {
			return out // the emulator itself is not there yet: Update Emulators first
		}
		home, dir := a.standaloneDir(e), filepath.Dir(exe)
		if e.layout != nil {
			e.layout(home, dir)
		}
		if e.needs == nil || len(e.needs(home, dir)) == 0 {
			return out
		}
		switch e.id {
		case "pcsx2":
			out = append(out, need{File: "a PS2 BIOS file", Alts: "any name ending in .bin, for example scph39001.bin",
				What: "The PlayStation 2's BIOS, read from your own console. One file of 4 MB is enough. It is copyrighted, so Jollycade does not download it.", Dir: filepath.Join(home, "bios")})
		case "rpcs3":
			out = append(out, need{File: "PS3UPDAT.PUP",
				What: "The PlayStation 3's system software. Sony gives it away: on playstation.com, look for the PS3 system software update and choose the download for updating from a computer. Jollycade installs it into RPCS3 the first time a PS3 game starts.", Dir: home})
		case "eden":
			out = append(out, need{File: "prod.keys",
				What: "The keys from your own Nintendo Switch, read from the console with a tool such as Lockpick. Switch games cannot be opened without them. Jollycade does not download them.", Dir: edenKeys(dir)})
		}
		return out
	}
	dirs := a.biosDirs(s)
	sysDir := dirs[0]
	for _, group := range s.BIOS {
		alts := strings.Split(group, "|")
		have := false
		for _, f := range alts {
			for _, d := range dirs {
				have = have || exists(filepath.Join(d, filepath.FromSlash(f)))
			}
		}
		if have {
			continue
		}
		n := need{File: filepath.Base(alts[0]), Dir: filepath.Join(sysDir, filepath.FromSlash(filepath.Dir(alts[0])))}
		var others []string
		for _, f := range alts[1:] {
			others = append(others, filepath.Base(f))
		}
		if len(others) > 0 {
			n.Alts = "or " + strings.Join(others, ", ")
		}
		n.What = biosWhat[s.ID]
		if n.What == "" {
			n.What = "The " + s.Name + "'s BIOS."
		}
		n.What += biosOrigin
		out = append(out, n)
	}
	return out
}

// openNeed opens the folder the system's nth missing file goes in, making it first.
func (a *App) openNeed(sysID string, n int) error {
	s := systemByID[sysID]
	if s == nil {
		return errors.New("unknown system")
	}
	needs := a.setupNeeds(s)
	if n < 0 || n >= len(needs) {
		return errors.New("That system has everything it needs.")
	}
	if err := os.MkdirAll(needs[n].Dir, 0o755); err != nil {
		return err
	}
	return shellOpen(needs[n].Dir)
}
