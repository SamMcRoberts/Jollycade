package main

// What kind of cabinet this is: a Polycade, or any other PC in an arcade cabinet.
//
// It is decided once, the first time Jollycade runs, by whether Polycade's own software
// is on the PC, and kept in state.json. A Polycade gets Polycade's screensaver gallery,
// marquee decal sets, platform logos, menu tune and its keyboard's light shortcuts, and
// the menu speaks of Polycade where that is what the owner has. Any other PC gets none of
// that: nothing is asked of Polycade's server, the screensavers are Jollycade's own
// (drawn by the menu itself, so they cost no download and no disk), and the wording
// names no Polycade. "cabinet" in config.json ("polycade" or "pc") overrides the choice.

import (
	"os"
	"path/filepath"
)

// polycadeFound: Polycade's software has been on this PC. Its settings folder, or its
// emulators folder, is there. A config that names a Polycade server to use counts too.
func (a *App) polycadeFound() bool {
	if a.cfg.PolycadeAPI != "" {
		return true
	}
	for _, d := range []string{polycadeData(), a.cfg.ImportFrom} {
		if d == "" {
			continue
		}
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}

// polycade reports which kind of cabinet this is, deciding it the first time it is asked.
// The answer is kept, so asking costs nothing after that.
func (a *App) polycade() bool {
	switch a.kind.Load() {
	case 1:
		return true
	case 2:
		return false
	}
	kind := a.cfg.Cabinet
	if kind != "polycade" && kind != "pc" {
		a.stMu.Lock()
		if a.st.Cabinet != "polycade" && a.st.Cabinet != "pc" {
			a.st.Cabinet = "pc"
			if a.polycadeFound() {
				a.st.Cabinet = "polycade"
			}
			logf("cabinet: set up as %q (Polycade's software %s)", a.st.Cabinet, map[bool]string{true: "found", false: "not found in " + filepath.Dir(polycadeData())}[a.st.Cabinet == "polycade"])
			a.saveState()
		}
		kind = a.st.Cabinet
		a.stMu.Unlock()
	}
	if kind == "polycade" {
		a.kind.Store(1)
		return true
	}
	a.kind.Store(2)
	return false
}

// The screensavers Jollycade draws itself (ui/app.js, SCENES). Ids are saved in state.json.
var saverScenes = []struct{ ID, Title, About string }{
	{"warp", "Warp", "Stars streaming past."},
	{"grid", "Neon Grid", "A sunset over an endless grid."},
	{"plasma", "Plasma", "Slow rolling color."},
	{"vectors", "Vectors", "Wireframe shapes turning in the dark."},
	{"bounce", "Bounce", "The sign that never quite hits the corner."},
}

func sceneKnown(id string) bool {
	for _, s := range saverScenes {
		if s.ID == id {
			return true
		}
	}
	return false
}
