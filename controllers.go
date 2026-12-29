package main

// Controllers: which controllers each game suits, the Controllers view that lists games by them,
// and the setting that keeps All Games to the controller that is plugged in.
//
// What an arcade game suits comes from controls.txt, made from MAME's own record of every game's
// controls (controls_gen.go) and looked up by the set's name, so it works for any arcade library
// and asks nothing of the network. Console and computer games are played on whatever is there, so
// they are listed under none, and count as games for a joystick in Match My Controller.

import (
	_ "embed"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed controls.txt
var controlsTxt string

type controllerType struct {
	ID, Name string
	letter   byte // in controls.txt
}

// The types Polycade sorts controllers into, in its order, and the Yoke.
var controllerTypes = []controllerType{
	{"4way", "4-Way Joysticks", '4'},
	{"buttons", "Buttons Only", 'b'},
	{"dual", "Dual Joysticks", 'd'},
	{"flight8", "Flight Stick (8-Way)", 'f'},
	{"flight", "Flight Stick (Analog)", 'a'},
	{"spinner", "Spinner", 's'},
	{"8way", "Standard (8-Way) Joysticks", '8'},
	{"trackball", "Trackball", 't'},
	{"yoke", "Yoke", 'y'},
}

// ctlSet is a set of controllerTypes, one bit each in that order.
type ctlSet uint16

// ctlPad is what a console or computer game suits: any joystick or pad. It has no tile of its own.
const ctlPad ctlSet = 1 << 15

func ctlBit(id string) ctlSet {
	if id == "pad" {
		return ctlPad
	}
	for i, c := range controllerTypes {
		if c.ID == id {
			return 1 << i
		}
	}
	return 0
}

func (s ctlSet) ids() []string {
	out := []string{} // a list, never null: the page reads it
	for i, c := range controllerTypes {
		if s&(1<<i) != 0 {
			out = append(out, c.ID)
		}
	}
	if s&ctlPad != 0 {
		out = append(out, "pad")
	}
	return out
}

func (s ctlSet) names() []string {
	out := []string{}
	for i, c := range controllerTypes {
		if s&(1<<i) != 0 {
			out = append(out, c.Name)
		}
	}
	return out
}

// arcadeControls is controls.txt, read the first time it is wanted.
var arcadeControls = sync.OnceValue(func() map[string]ctlSet {
	m := make(map[string]ctlSet, 13000)
	for _, line := range strings.Split(controlsTxt, "\n") {
		letters, sets, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok || letters == "#" {
			continue
		}
		var v ctlSet
		for i, c := range controllerTypes {
			if strings.IndexByte(letters, c.letter) >= 0 {
				v |= 1 << i
			}
		}
		for _, n := range strings.Fields(sets) {
			m[n] = v
		}
	}
	return m
})

// controllersFor says which controllers a game suits.
func controllersFor(g *Game) ctlSet {
	if s := systemByID[g.Sys]; s != nil && s.Arcade {
		return arcadeControls()[strings.ToLower(stem(g.Path))]
	}
	return ctlPad
}

// ---------- the Controllers view ----------

type controllerTile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Count    int    `json:"count"`
	Attached bool   `json:"attached"`
}

// controllers lists the types that have games, for the Controllers view.
func (a *App) controllers() []controllerTile {
	hid := a.hiddenSnap()
	on, _ := a.attached()
	var n [16]int
	a.mu.RLock()
	for _, g := range a.games {
		if g.ctl == 0 || !g.PrimAll || g.Hidden || hid.has(g) {
			continue
		}
		for i := range controllerTypes {
			if g.ctl&(1<<i) != 0 {
				n[i]++
			}
		}
	}
	a.mu.RUnlock()
	out := []controllerTile{}
	for i, c := range controllerTypes {
		if n[i] > 0 {
			out = append(out, controllerTile{c.ID, c.Name, n[i], on&(1<<i) != 0})
		}
	}
	return out
}

// ---------- the controller that is plugged in ----------

// Controllers that can be told apart by their USB ids, and what each one is. The plain joystick
// panels, 4-way and 8-way, are the same Xbox 360 pad to Windows, and so is a real one, so any of them
// is a joystick that does for both.
var knownControllers = []struct {
	usb, name string // usb: in the path Windows gives a HID device
	suits     ctlSet
}{
	{"vid_32be&pid_2051", "Yoke", ctlBit("yoke")},
	{"vid_32be&pid_2110", "Trackball", ctlBit("trackball")},                    // Polycade's TeeOff
	{"vid_32be&pid_20d0", "SpinFlight", ctlBit("spinner") | ctlBit("flight8")}, // Polycade's spinner and flight stick
	{"vid_045e&pid_028e", "Joystick", ctlBit("4way") | ctlBit("8way") | ctlBit("buttons") | ctlPad},
}

// attachedFrom picks the controllers Jollycade knows out of a list of HID device paths, as a set of
// their places in knownControllers.
func attachedFrom(ids []string) (on uint32) {
	for i, k := range knownControllers {
		if slices.ContainsFunc(ids, func(id string) bool { return strings.Contains(strings.ToLower(id), k.usb) }) {
			on |= 1 << i
		}
	}
	return on
}

// attached is what the controllers plugged in now are for, and what to call them.
func (a *App) attached() (v ctlSet, name string) {
	on, names := a.ctlOn.Load(), []string{}
	for i, k := range knownControllers {
		if on&(1<<i) != 0 {
			v |= k.suits
			names = append(names, k.name)
		}
	}
	return v, strings.Join(names, " and ")
}

// controllerWatcher notices a controller being plugged in or taken out and tells the page.
func (a *App) controllerWatcher() {
	for ; ; time.Sleep(3 * time.Second) {
		a.noteAttached(attachedFrom(hidIDs()))
	}
}

func (a *App) noteAttached(on uint32) {
	if a.ctlOn.Swap(on) == on {
		return
	}
	v, name := a.attached()
	logf("controllers: plugged in now: %s", firstNonEmpty(name, "none that can be told apart"))
	a.emit("controller", map[string]any{"attached": v.ids()})
}

// matchState is what the page needs for the Match My Controller setting: whether it is on, and what
// is plugged in, with a name for it.
func (a *App) matchState(on bool) map[string]any {
	v, name := a.attached()
	return map[string]any{"on": on, "attached": v.ids(), "name": name}
}

func (a *App) controllerRoutes(h func(string, http.HandlerFunc)) {
	h("/api/controllers", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]any{"list": a.controllers()}) })
}
