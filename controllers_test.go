package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What controls.txt says about games whose cabinets are well known, one or more for each rule in
// controls_gen.go. A new list from a newer MAME has to agree.
func TestArcadeControls(t *testing.T) {
	for set, want := range map[string]string{
		"pacman": "4way", "dkong": "4way", "mspacman": "4way", "qbert": "4way",
		"sf2": "8way", "galaga": "8way", "bublbobl": "8way", "invaders": "8way",
		"asteroid": "buttons", "robotron": "dual", "smashtv": "dual", "bzone": "dual",
		"tempest": "spinner", "arkanoid": "spinner", "sbrkout": "spinner", "ikari": "spinner 8way",
		"centiped": "trackball", "missile": "trackball", "gt97": "trackball", "ccastles": "trackball",
		"starwars": "flight yoke", "esb": "flight yoke", "jedi": "flight yoke", "firefox": "flight yoke", "aburner2": "flight yoke",
		"gloc": "flight yoke", "gforce2": "flight yoke", "sharrier": "flight yoke", "thndrbld": "flight yoke", "nightstr": "flight yoke",
		"stunrun": "flight yoke", "hydra": "flight yoke", "roadblst": "flight yoke", "paperboy": "flight yoke",
		"spyhunt": "yoke", "outrun": "yoke", "smgp": "yoke", "polepos": "spinner yoke", "xybots": "8way yoke", "ssprint": "spinner", "apb": "spinner", "llander": "buttons flight",
		"spacduel": "buttons", "tutankhm": "4way dual", "mario": "4way",
		"tron": "flight8 spinner", "dotron": "flight8 spinner", "zaxxon": "flight8 8way", "shollow": "flight8 8way",
		"paperboyr2": "flight yoke", // a clone follows its parent
		"archrivl":   "8way",        // a 49-way stick
		"dariusg":    "8way",        // its board lists a dial it never had
		"cbtime":     "8way",        // and so does the DECO Cassette
		"arkretrn":   "spinner",
		"term2":      "", "opwolf": "", "neogeo": "", "nosuchset": "",
	} {
		if got := strings.Join(arcadeControls()[set].ids(), " "); got != want {
			t.Errorf("%s suits %q, want %q", set, got, want)
		}
	}
	if n := len(arcadeControls()); n < 9000 {
		t.Errorf("only %d sets in controls.txt", n)
	}
}

// ctlLibrary is an arcade folder with a few games of each kind, and a console game.
func ctlLibrary(t *testing.T, a *App) {
	t.Helper()
	roms := filepath.Join(t.TempDir(), "roms")
	for _, f := range []string{"mame/starwars.zip", "mame/paperboy.zip", "mame/outrun.zip", "mame/tempest.zip", "mame/tron.zip", "mame/pacman.zip", "mame/SF2.zip", "mame/opwolf.zip", "nes/Alpha.nes"} {
		p := filepath.Join(roms, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("rom"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	games, unk := a.scanRoots([]string{roms}, func(string, int, int) {})
	a.setGames(games, unk)
	a.st.Setup = true
	if n := len(a.games); n != 9 {
		t.Fatalf("%d games in the library, want 9", n)
	}
}

func getJSON(t *testing.T, a *App, path string) map[string]any {
	t.Helper()
	w, mux := httptest.NewRecorder(), http.NewServeMux()
	a.routes(mux, "/t")
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/t/"+path, nil))
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("%s: %v\n%s", path, err, w.Body)
	}
	return m
}

func gameNames(m map[string]any) (out []string) {
	for _, r := range m["rows"].([]any) {
		out = append(out, strings.ToLower(r.([]any)[1].(string)))
	}
	slices.Sort(out)
	return
}

func TestControllersLists(t *testing.T) {
	a, _ := uiApp(t)
	if l := getJSON(t, a, "api/controllers")["list"]; l == nil || len(l.([]any)) != 0 {
		t.Fatalf("an empty library gave %v, want an empty list", l)
	}
	ctlLibrary(t, a)
	var got []string
	for _, x := range getJSON(t, a, "api/controllers")["list"].([]any) {
		m := x.(map[string]any)
		n := len(gameNames(getJSON(t, a, "api/games?ctl="+m["id"].(string))))
		if float64(n) != m["count"].(float64) {
			t.Errorf("%s says %v games and lists %d", m["id"], m["count"], n)
		}
		got = append(got, m["id"].(string))
	}
	if s := strings.Join(got, " "); s != "4way flight8 flight spinner 8way yoke" {
		t.Errorf("the tiles are %q", s)
	}
	if s := strings.Join(gameNames(getJSON(t, a, "api/games?ctl=yoke")), " "); s != "outrun paperboy starwars" {
		t.Errorf("yoke: %q", s)
	}
	if s := strings.Join(gameNames(getJSON(t, a, "api/games?ctl=4way,8way")), " "); s != "pacman sf2" {
		t.Errorf("two types at once: %q", s)
	}
	if s := strings.Join(gameNames(getJSON(t, a, "api/games?ctl=4way,8way,buttons,yoke,pad")), " "); s != "alpha outrun pacman paperboy sf2 starwars" {
		t.Errorf("a yoke and a joystick: %q", s)
	}
	// hidden games are not counted
	a.mu.RLock()
	id := a.games[slices.IndexFunc(a.games, func(g *Game) bool { return stem(g.Path) == "paperboy" })].ID
	a.mu.RUnlock()
	a.stMu.Lock()
	a.st.HideGame = map[string]bool{id: true}
	a.stMu.Unlock()
	for _, c := range a.controllers() {
		if c.ID == "yoke" && c.Count != 2 {
			t.Errorf("a hidden game is still counted: %d", c.Count)
		}
	}
}

func TestAttachedControllers(t *testing.T) {
	yoke := `\\?\HID#VID_32BE&PID_2051&MI_00#8&1a2b3c&0&0000#{4d1e55b2-f16f-11cf-88cb-001111000030}`
	pad := `\\?\HID#VID_045E&PID_028E&IG_00#8&1&0&0000#{4d1e55b2-f16f-11cf-88cb-001111000030}`
	ball := `\\?\HID#VID_32BE&PID_2110&MI_00#8&5&0&0000#{4d1e55b2-f16f-11cf-88cb-001111000030}`
	spin := `\\?\HID#VID_32BE&PID_20D0&MI_00#8&6&0&0000#{4d1e55b2-f16f-11cf-88cb-001111000030}`
	for _, c := range []struct {
		ids        []string
		suits, say string
	}{
		{nil, "", ""},
		{[]string{pad}, "4way buttons 8way pad", "Joystick"},
		{[]string{yoke}, "yoke", "Yoke"},
		{[]string{pad, yoke}, "4way buttons 8way yoke pad", "Yoke and Joystick"},
		{[]string{ball}, "trackball", "Trackball"},
		{[]string{spin}, "flight8 spinner", "SpinFlight"},
		{[]string{ball, yoke}, "trackball yoke", "Yoke and Trackball"},
	} {
		a := &App{}
		a.ctlOn.Store(attachedFrom(c.ids))
		if v, name := a.attached(); strings.Join(v.ids(), " ") != c.suits || name != c.say {
			t.Errorf("%q: %v %q, want %q %q", c.ids, v.ids(), name, c.suits, c.say)
		}
	}
}

// The Controllers entry in the side bar, its lists, and Match My Controller with a Yoke plugged in
// and taken out again.
func TestUIControllers(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	ctlLibrary(t, a)
	tiles := `[...document.querySelectorAll('#grid .tile .t')].map(x => x.textContent).join('|')`
	b.open(url)
	b.until("the games", `S.rows.length === 9`)
	if s := b.eval(`[...document.querySelectorAll('.side button')].map(x => x.dataset.view).join(' ')`); s != "all systems ctl cols fav recent search settings" {
		t.Fatalf("the side bar is %v", s)
	}
	b.eval(`document.querySelector('.side button[data-view=ctl]').click()`)
	b.until("the controllers", tiles+` === '4-Way Joysticks|Flight Stick (8-Way)|Flight Stick (Analog)|Spinner|Standard (8-Way) Joysticks|Yoke'`)
	b.until("a drawing on each", `document.querySelectorAll('#grid .tile .art.gen svg').length === 6 && document.querySelector('#viewTitle').textContent === 'Controllers'`)
	b.eval(`[...document.querySelectorAll('#grid .tile')].find(x => x.textContent.startsWith('Yoke')).click()`)
	b.until("the yoke games", `S.rows.length === 3 && document.querySelector('#viewTitle').textContent === 'Yoke' && document.querySelector('.side .current').dataset.view === 'ctl'`)
	b.key("Escape")
	b.until("back on the Yoke tile", `S.kind === 'systems' && S.rows[S.sel].name === 'Yoke'`)

	// a game's page names its controllers
	b.eval(`goView('all')`)
	b.until("the games", `S.kind === 'games' && S.rows.length === 9`)
	b.eval(`openDetail(S.rows.find(r => /tron/i.test(r[1]))[0]); 0`)
	b.until("Tron's controllers", `document.querySelector('.detail .facts')?.innerText.includes('Flight Stick (8-Way), Spinner')`)
	b.key("Escape")
	b.until("the page to close", `!S.stack.length`)

	// a yoke changes nothing until the setting is on
	a.noteAttached(attachedFrom([]string{"vid_32be&pid_2051"}))
	b.until("the page to hear of it", `S.boot.match.attached.length === 1`)
	time.Sleep(200 * time.Millisecond)
	if n := b.eval(`S.rows.length`); n != 9.0 {
		t.Fatalf("with the setting off a yoke left %v games", n)
	}
	b.eval(`document.querySelector('.side button[data-view=settings]').click()`)
	b.until("Settings to open", `document.querySelectorAll('#settings .set-tab').length === 5 && S.secShown === 0`)
	b.eval(`[...document.querySelectorAll('#settings .set-tab')].find(x => x.textContent === 'Controller').click()`)
	b.until("the setting", `[...document.querySelectorAll('#settings .btn')].some(x => x.textContent === 'Match My Controlleroff')`)
	b.eval(`[...document.querySelectorAll('#settings .btn')].find(x => x.textContent.startsWith('Match My Controller')).click()`)
	b.until("it to be on", `[...document.querySelectorAll('#settings .btn')].some(x => x.textContent === 'Match My Controlleron')`)
	a.stMu.Lock()
	on := a.st.MatchCtl
	a.stMu.Unlock()
	if !on {
		t.Fatal("the setting was not saved")
	}
	b.eval(`goView('all')`)
	b.until("only yoke games", `S.kind === 'games' && S.rows.length === 3 && document.querySelector('#viewTitle').textContent === 'Yoke Games'`)
	b.eval(`goView('ctl')`)
	b.until("the Yoke marked as plugged in", `[...document.querySelectorAll('#grid .tile .s')].filter(x => x.textContent === '3 games · plugged in').length === 1`)
	b.eval(`goView('all')`)
	b.until("only yoke games", `S.kind === 'games' && S.rows.length === 3`)
	chip := `document.querySelector('#bar [data-act=match]')`
	b.eval(chip + `.click()`)
	b.until("every game again", `S.rows.length === 9 && `+chip+`.getAttribute('aria-pressed') === 'false' && document.querySelector('#viewTitle').textContent === 'All Games'`)
	b.eval(chip + `.click()`)
	b.until("only yoke games again", `S.rows.length === 3`)
	// a joystick panel beside it brings its own games and the console's
	a.noteAttached(attachedFrom([]string{"vid_32be&pid_2051", "vid_045e&pid_028e&ig_00"}))
	b.until("yoke and joystick games", `S.rows.length === 6 && document.querySelector('#viewTitle').textContent === 'Yoke and Joystick Games'`)
	a.noteAttached(attachedFrom([]string{"vid_045e&pid_028e&ig_00"}))
	b.until("joystick games", `S.rows.length === 3 && document.querySelector('#viewTitle').textContent === 'Joystick Games'`)
	a.noteAttached(0)
	b.until("every game once it is unplugged", `S.rows.length === 9 && !`+chip)
	b.clean()
}

// A search started from inside a collection or a controller's games looks in the whole library,
// as the count in the search box always did. It used to stay inside the collection.
func TestUISearchLeavesCollection(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	ctlLibrary(t, a)
	b.open(url)
	b.until("the games", `S.rows.length === 9`)
	b.eval(`document.querySelector('.side button[data-view=ctl]').click()`)
	b.until("the controllers", `S.kind === 'systems' && S.rows.some(r => r.name === 'Yoke')`)
	b.eval(`[...document.querySelectorAll('#grid .tile')].find(x => x.textContent.startsWith('Yoke')).click()`)
	b.until("the yoke games", `S.kind === 'games' && S.rows.length === 3`)
	b.eval(`document.querySelector('.side button[data-view=search]').click()`)
	b.until("the search box", `document.querySelectorAll('.dialog .key').length > 40`)
	for _, ch := range "PAC" {
		b.eval(`[...document.querySelectorAll('.dialog .key')].find(x => x.textContent === ` + jsString(string(ch)) + `).click()`)
	}
	b.until("the count for the whole library", `document.querySelector('.dialog .sub').textContent === '1 match'`)
	b.eval(`[...document.querySelectorAll('.dialog .key')].find(x => x.textContent === 'Search').click()`)
	b.until("Pac-Man, which no yoke plays", `S.kind === 'games' && S.q === 'pac' && S.rows.length === 1 && !S.col`)
	b.clean()
}
