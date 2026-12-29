package main

// 2.0.0: hiding games and systems, the lock, play stats, collections, achievements,
// the CRT look, the controls card, manuals, trackball navigation.

import (
	"bufio"
	"errors"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------- hiding ----------

// hidden is a copy of what the user has hidden, safe to use without the state lock.
type hidden struct{ games, sys map[string]bool }

func (h hidden) has(g *Game) bool { return h.games[g.ID] || h.sys[g.Sys] }

func (a *App) hiddenSnap() hidden {
	a.stMu.Lock()
	defer a.stMu.Unlock()
	h := hidden{make(map[string]bool, len(a.st.HideGame)), make(map[string]bool, len(a.st.HideSys))}
	for k := range a.st.HideGame {
		h.games[k] = true
	}
	for k := range a.st.HideSys {
		h.sys[k] = true
	}
	return h
}

// ---------- the lock ----------
//
// A four-move stick code that keeps kids and guests out of Settings and away from
// anything that changes or closes the program. It is not security: the code sits in
// data\state.json, and deleting "lockCode" there removes it.

func validCode(c string) bool {
	if len(c) != 4 {
		return false
	}
	for _, ch := range c {
		if !strings.ContainsRune("udlr", ch) {
			return false
		}
	}
	return true
}

func (a *App) locked() bool {
	a.stMu.Lock()
	defer a.stMu.Unlock()
	return a.st.Lock != "" && time.Now().After(a.unlockUntil)
}

// guarded routes answer "locked" until the code has been entered.
var guarded = map[string]bool{"/api/quit": true, "/api/uninstall": true, "/api/reset": true, "/api/power": true, "/api/hide": true,
	"/api/hidesys": true, "/api/roms": true, "/api/artfolder": true, "/api/update": true, "/api/autostart": true, "/api/open": true, "/api/assign": true, "/api/install": true, "/api/upinstall": true, "/api/findartkey": true, "/api/artpick": true, "/api/guide": true, "/api/lights": true, "/api/hardware": true}

// ---------- play time ----------

func (a *App) addPlaytime(id string, d time.Duration) {
	if d < 5*time.Second || d > 48*time.Hour {
		return
	}
	a.stMu.Lock()
	ps := a.st.Plays[id]
	if ps == nil {
		ps = &PlayStat{}
		a.st.Plays[id] = ps
	}
	ps.Secs += int64(d.Seconds())
	a.saveStateUnlock()
}

// ---------- collections ----------

// maxPlayers is the largest number up to 16 in a players value such as "1-2" or "4 players". It
// runs for every game when a players collection is listed, so it allocates nothing.
func maxPlayers(s string) int {
	n, v, digits := 0, 0, 0
	for i := 0; i <= len(s); i++ {
		if i < len(s) && s[i] >= '0' && s[i] <= '9' {
			if digits++; v <= 16 { // past 16 it can only grow: stop counting, it is not wanted
				v = v*10 + int(s[i]-'0')
			}
			continue
		}
		if digits > 0 && v > n && v <= 16 {
			n = v
		}
		v, digits = 0, 0
	}
	return n
}

// mainGenre trims "Platform / Run & Jump" and "Action-Platform" style values to their head.
func mainGenre(s string) string {
	s = strings.TrimSpace(s)
	for _, sep := range []string{" / ", "/", ",", " - "} {
		if i := strings.Index(s, sep); i > 0 {
			s = s[:i]
		}
	}
	s = strings.TrimSpace(s)
	if len(s) < 3 || len(s) > 24 {
		return ""
	}
	return s
}

func (a *App) inCollection(g *Game, col string, beaten map[string]bool) bool {
	switch {
	case col == "2p":
		return maxPlayers(g.Players) >= 2
	case col == "4p":
		return maxPlayers(g.Players) >= 4
	case col == "beaten":
		return beaten[g.ID]
	case strings.HasPrefix(col, "genre:"):
		return strings.EqualFold(mainGenre(g.Genre), col[6:])
	}
	return false
}

func (a *App) beatenSnap() map[string]bool {
	a.stMu.Lock()
	defer a.stMu.Unlock()
	m := make(map[string]bool, len(a.st.Beaten))
	for k := range a.st.Beaten {
		m[k] = true
	}
	return m
}

type collection struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	Kind  string `json:"kind"`
}

func (a *App) collections() []collection {
	hid, beaten := a.hiddenSnap(), a.beatenSnap()
	two, four, done, all := 0, 0, 0, 0
	genres := map[string]int{}
	a.mu.RLock()
	for _, g := range a.games {
		if !g.PrimAll || g.Hidden || hid.has(g) {
			continue
		}
		all++
		if p := maxPlayers(g.Players); p >= 2 {
			two++
			if p >= 4 {
				four++
			}
		}
		if beaten[g.ID] {
			done++
		}
		if gn := mainGenre(g.Genre); gn != "" {
			genres[strings.ToLower(gn)+"\x00"+gn]++
		}
	}
	a.mu.RUnlock()
	out := []collection{{"random", "Surprise Me", all, "random"}}
	if two > 0 {
		out = append(out, collection{"2p", "Two Players", two, "players"})
	}
	if four > 0 {
		out = append(out, collection{"4p", "Four Players", four, "players"})
	}
	if done > 0 {
		out = append(out, collection{"beaten", "Beaten", done, "beaten"})
	}
	// genres: merge spellings that differ only by case, keep the ones worth a tile
	merged := map[string]collection{}
	for k, n := range genres {
		parts := strings.SplitN(k, "\x00", 2)
		c := merged[parts[0]]
		if c.Name == "" || parts[1] < c.Name {
			c.Name = parts[1]
		}
		c.Count += n
		merged[parts[0]] = c
	}
	var gs []collection
	for _, c := range merged {
		if c.Count >= 5 {
			gs = append(gs, collection{"genre:" + c.Name, c.Name, c.Count, "genre"})
		}
	}
	sort.Slice(gs, func(i, j int) bool {
		if gs[i].Count != gs[j].Count {
			return gs[i].Count > gs[j].Count
		}
		return gs[i].Name < gs[j].Name
	})
	if len(gs) > 20 {
		gs = gs[:20]
	}
	sort.Slice(gs, func(i, j int) bool { return gs[i].Name < gs[j].Name })
	return append(out, gs...)
}

// ---------- the CRT look ----------

func (a *App) raSetting(key string) string {
	f, err := os.Open(filepath.Join(a.retroArchDir(), "retroarch.cfg"))
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if ok && strings.TrimSpace(k) == key {
			return strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return ""
}

var crtPresets = map[string][]string{
	"light": {"crt/zfast-crt", "crt/crt-pi", "crt/crt-easymode", "crt/crt-geom"},
	"heavy": {"crt/crt-geom", "crt/crt-lottes", "crt/crt-easymode", "crt/zfast-crt"},
}

// crtShader finds a shader preset for the chosen look that matches RetroArch's video
// driver. "" means there is none on this machine, and the game starts without it.
func (a *App) crtShader(level string) string {
	names := crtPresets[level]
	if names == nil {
		return ""
	}
	kinds := [][2]string{{"shaders_slang", ".slangp"}, {"shaders_glsl", ".glslp"}}
	if a.raSetting("video_driver") == "gl" {
		kinds[0], kinds[1] = kinds[1], kinds[0]
	}
	for _, k := range kinds {
		for _, n := range names {
			for _, root := range []string{k[0], filepath.Join(k[0], k[0])} { // the second form: a zip that carried its own top folder
				if p := filepath.Join(a.retroArchDir(), "shaders", root, filepath.FromSlash(n)+k[1]); exists(p) {
					return p
				}
			}
		}
	}
	return ""
}

func (a *App) installShaders() error {
	base := "https://buildbot.libretro.com/assets/frontend/"
	var last error
	for _, n := range []string{"shaders_slang", "shaders_glsl"} {
		dir := filepath.Join(a.retroArchDir(), "shaders", n)
		if exists(filepath.Join(dir, "crt")) || exists(filepath.Join(dir, n, "crt")) {
			continue
		}
		a.status("Downloading CRT shaders…")
		tmp := a.p("data", n+".zip")
		if err := downloadFile(base+n+".zip", tmp, func(done, total int64) {}); err != nil {
			last = err
			continue
		}
		if err := a.extract(tmp, dir); err != nil {
			last = err
		}
		os.Rename(tmp, tmp+".done") // kept out of the way; nothing is deleted
	}
	return last
}

// ---------- the controls card ----------

var padNames = []string{"b", "y", "select", "start", "up", "down", "left", "right", "a", "x", "l", "r", "l2", "r2", "l3", "r3"}

// what each RetroPad button does on a system's own controller
var padLayouts = map[string]map[string]string{
	"nes":     {"b": "B", "a": "A", "y": "Turbo B", "x": "Turbo A"},
	"snes":    {"b": "B", "a": "A", "y": "Y", "x": "X", "l": "L", "r": "R"},
	"genesis": {"y": "A", "b": "B", "a": "C", "l": "X", "x": "Y", "r": "Z"},
	"sms":     {"b": "1", "a": "2"},
	"gb":      {"b": "B", "a": "A"},
	"gba":     {"b": "B", "a": "A", "l": "L", "r": "R"},
	"pce":     {"b": "II", "a": "I"},
	"psx":     {"b": "Cross", "a": "Circle", "y": "Square", "x": "Triangle", "l": "L1", "r": "R1", "l2": "L2", "r2": "R2"},
	"neogeo":  {"b": "A", "a": "B", "y": "C", "x": "D"},
}

var sysLayout = map[string]string{"nes": "nes", "nesh": "nes", "fds": "nes", "snes": "snes", "genesis": "genesis", "megadrive": "genesis", "megadrive-japan": "genesis",
	"genh": "genesis", "segacd": "genesis", "sega32x": "genesis", "mastersystem": "sms", "gamegear": "sms", "sg-1000": "sms", "gb": "gb", "gbc": "gb", "gba": "gba",
	"pcengine": "pce", "tg16": "pce", "sgfx": "pce", "psx": "psx", "neogeo": "neogeo"}

// RetroArch files remaps under the core's display name
var coreFolder = map[string]string{"nestopia": "Nestopia", "fceumm": "FCEUmm", "snes9x": "Snes9x", "genesis_plus_gx": "Genesis Plus GX", "picodrive": "PicoDrive",
	"gambatte": "Gambatte", "mgba": "mGBA", "vba_next": "VBA Next", "vbam": "VBA-M", "mednafen_pce_fast": "Beetle PCE Fast", "mednafen_supergrafx": "Beetle SuperGrafx",
	"mednafen_psx": "Beetle PSX", "mednafen_psx_hw": "Beetle PSX HW", "pcsx_rearmed": "PCSX-ReARMed", "swanstation": "SwanStation", "fbneo": "FinalBurn Neo"}

// the control panel reports as an Xbox pad, which RetroArch reads as these RetroPad buttons
var panelButtons = [][3]string{{"A", "g", "b"}, {"B", "r", "a"}, {"X", "b", "y"}, {"Y", "y", "x"}, {"LB", "o", "l"}, {"RB", "p", "r"}, {"LT", "w", "l2"}, {"RT", "w", "r2"}}

// readRemap returns, for player 1, which RetroPad function each physical button was given.
func readRemap(path string) map[string]string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	m := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || !strings.HasPrefix(k, "input_player1_btn_") {
			continue
		}
		n, err := strconv.Atoi(strings.Trim(strings.TrimSpace(v), `"`))
		if err != nil {
			continue
		}
		to := "" // -1: the button does nothing
		if n >= 0 && n < len(padNames) {
			to = padNames[n]
		}
		m[k[len("input_player1_btn_"):]] = to
	}
	return m
}

func (a *App) controlsFor(g *Game) map[string]any {
	s := systemByID[g.Sys]
	lay := padLayouts[sysLayout[g.Sys]]
	if lay == nil || s.Emu != "retroarch" {
		return map[string]any{"rows": []any{}}
	}
	core, _ := a.emuFor(s)
	var remap map[string]string
	checked := false
	if folder := coreFolder[core]; folder != "" {
		checked = true
		dir := filepath.Join(a.retroArchDir(), "config", "remaps", folder)
		for _, n := range []string{stem(g.Path), filepath.Base(filepath.Dir(g.Path)), folder} {
			if remap = readRemap(filepath.Join(dir, n+".rmp")); remap != nil {
				break
			}
		}
	}
	rows := []any{}
	for _, pb := range panelButtons {
		fn := pb[2]
		if to, ok := remap[pb[2]]; ok {
			fn = to
		}
		does := lay[fn]
		switch fn {
		case "left", "right", "up", "down":
			does = "D-pad " + strings.ToUpper(fn[:1]) + fn[1:]
		case "start":
			does = "Start"
		case "select":
			does = "Select"
		}
		if does != "" {
			rows = append(rows, map[string]any{"panel": pb[0], "color": pb[1], "does": does})
		}
	}
	return map[string]any{"rows": rows, "system": s.Name, "checked": checked, "mapped": remap != nil}
}

// ---------- manuals ----------

// manualFor is the game's guidebook: the one saved from the menu (see guides.go), else a
// manual kept with the ROMs.
func (a *App) manualFor(g *Game) (path, kind string) {
	if g.Path == "" {
		return "", ""
	}
	if p := fileIfExists(a.guideFile(g)); p != "" {
		return p, "pdf"
	}
	dir, st := filepath.Dir(g.Path), stem(g.Path)
	for _, sub := range []string{"manuals", "manual", filepath.Join("media", "manuals"), filepath.Join("media", "manual")} {
		for _, ext := range []string{".pdf", ".png", ".jpg", ".jpeg", ".webp"} {
			if p := filepath.Join(dir, sub, st+ext); exists(p) {
				if ext == ".pdf" {
					return p, "pdf"
				}
				return p, "image"
			}
		}
	}
	return "", ""
}

// ---------- routes ----------

func (a *App) v2Routes(h func(string, http.HandlerFunc)) {
	ok := func(w http.ResponseWriter, err error) {
		m := map[string]any{"ok": err == nil}
		if err != nil {
			m["error"] = err.Error()
		}
		writeJSON(w, m)
	}
	flag := func(m *map[string]bool, id string, on bool) {
		a.stMu.Lock()
		if *m == nil {
			*m = map[string]bool{}
		}
		if on {
			(*m)[id] = true
		} else {
			delete(*m, id)
		}
		a.saveStateUnlock()
	}
	h("/api/hide", func(w http.ResponseWriter, r *http.Request) {
		flag(&a.st.HideGame, r.URL.Query().Get("id"), r.URL.Query().Get("on") == "1")
		ok(w, nil)
	})
	h("/api/hidesys", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if systemByID[id] == nil {
			ok(w, errors.New("unknown system"))
			return
		}
		flag(&a.st.HideSys, id, r.URL.Query().Get("on") == "1")
		ok(w, nil)
	})
	h("/api/hidden", func(w http.ResponseWriter, r *http.Request) {
		hid := a.hiddenSnap()
		counts := map[string]int{}
		games := []map[string]any{}
		a.mu.RLock()
		for _, g := range a.games {
			if g.Hidden {
				continue
			}
			if g.PrimSys {
				counts[g.Sys]++
			}
			if hid.games[g.ID] {
				games = append(games, map[string]any{"id": g.ID, "title": g.Title, "sys": systemByID[g.Sys].Name})
			}
		}
		a.mu.RUnlock()
		sort.Slice(games, func(i, j int) bool { return games[i]["title"].(string) < games[j]["title"].(string) })
		sys := []map[string]any{}
		for _, s := range systems {
			if n := counts[s.ID]; n > 0 {
				sys = append(sys, map[string]any{"id": s.ID, "name": s.Name, "games": n, "hidden": hid.sys[s.ID]})
			}
		}
		sort.Slice(sys, func(i, j int) bool { return sys[i]["name"].(string) < sys[j]["name"].(string) })
		writeJSON(w, map[string]any{"games": games, "systems": sys})
	})
	h("/api/beaten", func(w http.ResponseWriter, r *http.Request) {
		flag(&a.st.Beaten, r.URL.Query().Get("id"), r.URL.Query().Get("on") == "1")
		ok(w, nil)
	})
	h("/api/collections", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]any{"list": a.collections()}) })
	a.controllerRoutes(h)
	h("/api/random", func(w http.ResponseWriter, r *http.Request) {
		hid := a.hiddenSnap()
		var pool []string
		a.mu.RLock()
		for _, g := range a.games {
			if g.PrimAll && !g.Hidden && !hid.has(g) {
				pool = append(pool, g.ID)
			}
		}
		a.mu.RUnlock()
		if len(pool) == 0 {
			ok(w, errors.New("there are no games yet"))
			return
		}
		writeJSON(w, map[string]any{"ok": true, "id": pool[rand.Intn(len(pool))]})
	})
	h("/api/unlock", func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		good := a.st.Lock == "" || r.URL.Query().Get("code") == a.st.Lock
		if good {
			a.unlockUntil = time.Now().Add(10 * time.Minute)
		}
		a.stMu.Unlock()
		if !good {
			time.Sleep(600 * time.Millisecond) // slows down guessing
			ok(w, errors.New("That is not the code."))
			return
		}
		ok(w, nil)
	})
	h("/api/relock", func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		a.unlockUntil = time.Time{}
		a.stMu.Unlock()
		ok(w, nil)
	})
	h("/api/lock", func(w http.ResponseWriter, r *http.Request) { // set a code, or clear it with an empty one
		if a.locked() {
			ok(w, errors.New("locked"))
			return
		}
		code := r.URL.Query().Get("code")
		if code != "" && !validCode(code) {
			ok(w, errors.New("the code is four stick moves"))
			return
		}
		a.stMu.Lock()
		a.st.Lock = code
		a.unlockUntil = time.Now().Add(10 * time.Minute)
		a.saveStateUnlock()
		logf("lock: %v", code != "")
		ok(w, nil)
	})
	h("/api/controls", func(w http.ResponseWriter, r *http.Request) {
		a.mu.RLock()
		g := a.byID[r.URL.Query().Get("id")]
		a.mu.RUnlock()
		if g == nil {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, a.controlsFor(g))
	})
	h("/manual", func(w http.ResponseWriter, r *http.Request) {
		a.mu.RLock()
		g := a.byID[r.URL.Query().Get("id")]
		a.mu.RUnlock()
		if g == nil {
			http.NotFound(w, r)
			return
		}
		p, _ := a.manualFor(g)
		if p == "" {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, p)
	})
	h("/api/extras", func(w http.ResponseWriter, r *http.Request) { // what Settings needs to draw the new switches
		a.stMu.Lock()
		crt, ch, hard, tb, speed, lock := a.st.CRT, a.st.Cheevos, a.st.CheevosHard, a.st.Trackball, a.st.AttractSpeed, a.st.Lock != ""
		nh, ns := len(a.st.HideGame), len(a.st.HideSys)
		a.stMu.Unlock()
		writeJSON(w, map[string]any{"crt": crt, "crtLight": a.crtShader("light") != "", "crtHeavy": a.crtShader("heavy") != "", "cheevos": ch, "cheevosHard": hard,
			"cheevosUser": a.raSetting("cheevos_username"), "trackball": tb, "attractSpeed": speed, "lock": lock, "hiddenGames": nh, "hiddenSystems": ns,
			"detail": detailLabel(), "hardware": hardwareNow()})
	})
}

func (a *App) trackballOn() bool {
	a.stMu.Lock()
	defer a.stMu.Unlock()
	return a.st.Trackball
}
