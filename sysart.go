package main

// Pictures for the tiles on the Systems screen.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var handhelds = map[string]bool{"gb": true, "gbc": true, "gba": true, "nds": true, "virtualboy": true, "gameandwatch": true, "gamegear": true,
	"psp": true, "pspminis": true, "ngp": true, "ngpc": true, "atarilynx": true}
var computers = map[string]bool{"atari800": true, "atarist": true, "amiga": true, "c64": true, "amstradcpc": true, "zxspectrum": true, "msx": true, "msx2": true,
	"apple2": true, "apple2gs": true}

// sysKind picks which built-in drawing stands in when a system has no picture of its own.
func sysKind(s *System) string {
	switch {
	case s.Emu == "pc":
		return "pc"
	case s.Arcade || s.romSet() || s.Emu == "openbor":
		return "arcade"
	case handhelds[s.ID]:
		return "handheld"
	case computers[s.ID]:
		return "computer"
	}
	return "console"
}

// polycadeIcon maps a system to the name Polycade files its own platform logo under.
var polycadeIcon = map[string]string{"3do": "3do", "atari2600": "atari2600", "atomiswave": "atomiswave", "c64": "c64", "dreamcast": "dreamcast",
	"gb": "gb", "gba": "gba", "gbc": "gbc", "genesis": "genesis", "genh": "genesis", "gamegear": "gg", "atarilynx": "lynx", "mastersystem": "mastersystem",
	"n64": "n64", "naomi": "naomi", "nds": "nds", "nes": "nes", "nesh": "nes", "psp": "psp", "pspminis": "psp", "snes": "snes", "steam": "steam",
	"tg16": "turbografx16", "vectrex": "vectrex"}

var (
	polyOnce  sync.Once
	polyFiles map[string]string
)

// polycadeIcons indexes the platform logos Polycade downloaded for itself, read in place, never copied.
func polycadeIcons() map[string]string {
	polyOnce.Do(func() {
		polyFiles = map[string]string{}
		dir := filepath.Join(polycadeData(), "icons", "platform")
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			n := e.Name()
			i := strings.LastIndex(n, "-")
			fi, err := e.Info()
			if e.IsDir() || i <= 0 || err != nil || fi.Size() < 3000 || !strings.HasSuffix(strings.ToLower(n), ".png") {
				continue // the tiny ones are thumbnails too small to show on a tile
			}
			polyFiles[strings.ToLower(n[:i])] = filepath.Join(dir, n)
		}
	})
	return polyFiles
}

// sysImage: a picture the user put in the "systems" folder, named after the system id, else Polycade's logo.
func (a *App) sysImage(id string) string {
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp", ".svg"} {
		if p := a.p("systems", id+ext); exists(p) {
			return p
		}
	}
	if n := polycadeIcon[id]; n != "" && a.polycade() {
		return polycadeIcons()[n]
	}
	return ""
}

func (a *App) hSysImg(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if systemByID[id] == nil {
		http.NotFound(w, r)
		return
	}
	p := a.sysImage(id)
	if p == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "max-age=600")
	http.ServeFile(w, r, p)
}
