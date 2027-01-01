package main

// The menu, run for real: ui/app.js in headless Chrome against a real App (see
// browser_test.go). These are the regression tests for things that only go wrong on
// screen. Each one ends with b.clean(): the page must not have thrown anything.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// what the page asked the server for, so a test can tell that a key press did nothing
var (
	uiAskedMu sync.Mutex
	uiAsked   []string
)

func asked(part string) bool {
	uiAskedMu.Lock()
	defer uiAskedMu.Unlock()
	for _, u := range uiAsked {
		if strings.Contains(u, part) {
			return true
		}
	}
	return false
}

// uiApp is an App with its web server, as main() sets it up, in a folder of its own.
// Nothing in it reaches the network: Polycade's server is a local stand-in.
func uiApp(t *testing.T) (*App, string) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("APPDATA", filepath.Join(base, "appdata")) // no real Polycade install leaks in
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "appdata"))
	poly := fakePolycade(t)
	t.Cleanup(poly.Close)
	catMu.Lock()
	catList, catErr = map[string][]playlist{}, map[string]error{}
	catMu.Unlock()
	a := &App{dir: filepath.Join(base, "Jollycade"), byID: map[string]*Game{}, subs: map[chan string]bool{}}
	a.st.Plays, a.st.Fav = map[string]*PlayStat{}, map[string]bool{}
	a.st.Fetched = true
	os.MkdirAll(a.p("data"), 0o755)
	a.cfg.RetroArchDir, a.cfg.MameDir = a.p("emulators", "retroarch"), a.p("emulators", "mame")
	a.cfg.PolycadeAPI = poly.URL + "/api/v2"
	a.cfg.UpdateURL = "http://127.0.0.1:9/" // nothing listens there: a stray check fails fast
	mux := http.NewServeMux()
	a.routes(mux, "/t")
	uiAskedMu.Lock()
	uiAsked = nil
	uiAskedMu.Unlock()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uiAskedMu.Lock()
		uiAsked = append(uiAsked, r.URL.RequestURI())
		uiAskedMu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	srv.Config.Handler = localUI(srv.Listener.Addr().String(), srv.Config.Handler)
	srv.Start()
	t.Cleanup(func() {
		srv.CloseClientConnections() // the page's event stream stays open for as long as the browser does
		srv.Close()
	})
	return a, srv.URL + "/t/"
}

// romFolder makes a small ROM folder: two NES games (one with a picture) and one SNES game.
func romFolder(t *testing.T, dir string) string {
	t.Helper()
	for _, f := range []string{"nes/Alpha.nes", "nes/Beta.nes", "nes/images/Alpha-image.png", "snes/Gamma.sfc"} {
		p := filepath.Join(dir, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		body := []byte("rom")
		if strings.HasSuffix(f, ".png") {
			body = png1
		}
		if err := os.WriteFile(p, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// withLibrary gives the App a scanned library, as after setup.
func withLibrary(t *testing.T, a *App) {
	t.Helper()
	roms := romFolder(t, filepath.Join(filepath.Dir(a.dir), "roms"))
	a.cfg.RomRoots = []string{roms}
	games, unk := a.scanRoots([]string{roms}, nil)
	if len(games) != 3 {
		t.Fatalf("test library: %d games", len(games))
	}
	a.setGames(games, unk)
	a.st.Setup = true
}

// 2.4.0 shipped with first-run setup broken: with no ROM folder chosen yet the page got
// romRoots as null, Choose Folder threw, and the dialog just closed (#31). This walks the
// whole of setup on a fresh install, through the folder picker, to a library on screen.
func TestUIFirstRunSetup(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	roms := romFolder(t, filepath.Join(filepath.Dir(a.dir), "roms"))
	b.open(url)
	if b.dialog() == "Welcome to Jollycade" { // only where installing to C:\Jollycade is offered
		b.press("Run From This Folder")
	}
	b.untilDialog("Where Are Your Games?")
	b.press("Choose Folder")
	b.untilDialog("Choose Your ROM Folder")
	// walk the picker down to the folder, one level at a time, as on the cabinet
	parts := strings.Split(strings.Trim(filepath.ToSlash(roms), "/"), "/")
	b.press("/")
	for _, p := range parts {
		b.press(p)
		b.until("the picker to open "+p, `document.querySelector('#overlays .sub').textContent.includes(`+jsString("/"+p)+`)`)
	}
	b.until("the picker to count the system folders", `document.querySelector('#overlays .sub').textContent.includes('2 game systems found here')`)
	b.press("Use This Folder")
	b.untilDialog("Download Emulators?")
	b.press("Later")
	b.untilDialog("Download Box Art?")
	b.press("No")
	b.untilDialog("Start Jollycade With Windows?")
	b.press("No")
	b.untilDialog("All Set")
	b.press("Start Playing")
	b.until("the three games to show", `document.querySelectorAll('#grid .tile').length === 3`)
	if got := a.romRoots(); len(got) != 1 || got[0] != roms {
		t.Fatalf("ROM folder saved as %v, want %s", got, roms)
	}
	a.stMu.Lock()
	done, art := a.st.Setup, a.st.Art
	a.stMu.Unlock()
	if !done || art {
		t.Fatalf("setup done %v, box art %v", done, art)
	}
	b.clean()
}

// Every screen of the menu opens without an error: the game list, a game's page, each
// Settings section, What's New (2.3.0) and the Tile Pictures setting (#2).
func TestUILibraryAndSettings(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	withLibrary(t, a)
	b.open(url)
	b.until("the three games to show", `document.querySelectorAll('#grid .tile').length === 3`)
	if b.dialog() != "" {
		t.Fatalf("a dialog opened by itself: %q", b.dialog())
	}
	b.press("Alpha")
	b.until("Alpha's page", `S.stack.some(o => o.name === 'detail')`)
	b.key("Escape")
	b.until("the page to close", `!S.stack.length`)

	// Search (2.5.5 asks only for the number of matches while a name is typed): the count shows,
	// Cancel changes nothing, and Search lists the match
	b.eval(`document.querySelector('.side button[data-view=search]').click()`)
	b.untilDialog("Search")
	b.press("A")
	b.press("L")
	b.until("the number of matches", `document.querySelector('.dialog .sub').textContent === '1 match'`)
	b.press("Cancel")
	b.until("the search box to close", `!S.stack.length`)
	if n := b.eval(`document.querySelectorAll('#grid .tile').length`); n != float64(3) {
		t.Fatalf("cancelling a search changed the list: %v tiles", n)
	}
	b.eval(`document.querySelector('.side button[data-view=search]').click()`)
	b.untilDialog("Search")
	b.press("Z")
	b.until("no matches to be said", `document.querySelector('.dialog .sub').textContent === 'No matches'`)
	b.press("Delete")
	b.press("A")
	b.press("L")
	b.until("the number of matches", `document.querySelector('.dialog .sub').textContent === '1 match'`)
	b.press("Search")
	b.until("the one match to be listed", `!S.stack.length && document.querySelectorAll('#grid .tile').length === 1`)
	b.eval(`document.querySelector('.side button[data-view=all]').click()`)
	b.until("all three games again", `document.querySelectorAll('#grid .tile').length === 3`)

	b.eval(`document.querySelector('.side button[data-view=systems]').click()`)
	b.until("the systems", `document.querySelectorAll('#grid .tile').length === 2`)
	b.eval(`document.querySelector('.side button[data-view=settings]').click()`)
	b.until("Settings to open", `document.querySelectorAll('#settings .set-tab').length === 5 && S.secShown === 0`)
	for _, sec := range [][2]string{{"Screensavers", "savers"}, {"Games", "games"}, {"Emulators", "emus"}, {"Controller", "pad"}, {"General", "general"}} {
		b.eval(`[...document.querySelectorAll('#settings .set-tab')].find(x => x.textContent === ` + jsString(sec[0]) + `).click()`)
		b.until("Settings > "+sec[0], `document.querySelector('#settings .set-pane').dataset.sec === `+jsString(sec[1])+` && S.secShown === S.setSec`)
	}
	for _, want := range []string{"Check for Updates", "Weekly Update Check", "What's New", "Lock"} {
		if !b.hasButton(want) {
			t.Fatalf("Settings > General has no %q: %v", want, b.screen())
		}
	}
	b.press("What's New")
	b.untilDialog("New in Jollycade " + version)
	b.until("this version's notes", `document.querySelectorAll('.wn-list dt').length > 0`)
	b.press("OK")
	b.until("the notes to close", `!S.stack.length`)

	b.eval(`[...document.querySelectorAll('#settings .set-tab')].find(x => x.textContent === 'Games').click()`)
	// the Art Folder setting (2.5.0): off until a folder is chosen, and its picker is the art one
	b.press("Art Folder")
	b.untilDialog("Choose Your Art Folder")
	b.press("Cancel")
	b.until("the picker to close", `!S.stack.length`)

	// Settings with more than two choices open a list (3.0.0), in place of stepping through them.
	rowSays := func(label, value string) string {
		return `[...document.querySelectorAll('#settings .btn')].some(x => x.querySelector('.lbl') && x.querySelector('.lbl').textContent === ` + jsString(label) + ` && x.textContent.includes(` + jsString(value) + `))`
	}
	b.eval(`[...document.querySelectorAll('#settings .set-tab')].find(x => x.textContent === 'Screensavers').click()`)
	b.press("Starts After")
	b.untilDialog("Screensaver Starts After")
	b.press("10 minutes")
	b.until("the screensaver to start after 10 minutes", "!S.stack.length && "+rowSays("Starts After", "10 min"))
	b.press("Starts After")
	b.untilDialog("Screensaver Starts After")
	b.press("Cancel")
	b.until("Cancel to leave it at 10 minutes", "!S.stack.length && "+rowSays("Starts After", "10 min"))
	b.eval(`[...document.querySelectorAll('#settings .set-tab')].find(x => x.textContent === 'Emulators').click()`)
	b.press("Switch Game Detail")
	b.untilDialog("Switch Game Detail")
	b.until("each level to say what it does", `[...document.querySelectorAll('.dialog .btn small')].some(x => x.textContent.includes('Half resolution'))`)
	b.press("Fastest")
	b.until("Switch games set to fastest", "!S.stack.length && "+rowSays("Switch Game Detail", "fastest"))
	if detailLevel() != 1 {
		t.Fatalf("choosing Fastest left the level at %d", detailLevel())
	}
	b.press("Switch Game Detail")
	b.untilDialog("Switch Game Detail")
	b.press("Auto")
	b.until("Switch games back on auto", "!S.stack.length && "+rowSays("Switch Game Detail", "auto ("))
	// What a system needs from its owner (3.0.0): the file, what it is, where it goes, a button for the folder.
	b.eval(`window.needsDone = null; showNeeds('Sega CD', 'segacd', [{ file: 'bios_CD_U.bin', alts: 'or bios_CD_E.bin', what: 'The Sega CD BIOS.', dir: 'C:\\Arcade\\system' }], async () => []).then(v => { window.needsDone = v === true }); 0`)
	b.untilDialog("Sega CD Needs a File From You")
	b.until("the file, its other name and its folder", `(t => t.includes('bios_CD_U.bin (or bios_CD_E.bin)') && t.includes('Put it in C:\\Arcade\\system'))(document.querySelector('.dialog .sub').textContent)`)
	b.press("Open the Folder")
	b.untilDialog("Sega CD Needs a File From You")
	b.press("Check Again")
	b.until("the dialog to close once the file is there", `!S.stack.length && window.needsDone === true`)
	b.eval(`[...document.querySelectorAll('#settings .set-tab')].find(x => x.textContent === 'Games').click()`)
	if a.artFolder() != "" {
		t.Fatal("cancelling the picker set an art folder")
	}
	// Find Missing Art (2.6.0) with no key: it says how to get one and looks nothing up
	b.press("Find Missing Art")
	b.untilDialog("Find Missing Art")
	b.press("OK")
	b.until("the note to close", `!S.stack.length`)
	if asked("findart?go") {
		t.Fatal("Find Missing Art started with no key")
	}
	b.press("Tile Pictures")
	b.until("tiles to fill", `document.body.classList.contains('fill')`)
	a.stMu.Lock()
	fill := a.st.TileFill
	a.stMu.Unlock()
	if !fill {
		t.Fatal("Tile Pictures was not saved")
	}
	b.clean()
}

// Find Missing Art (2.6.0, #35) from the menu, against a stand-in SteamGridDB: the button says
// what there is to look up, asks first, shows the art it found without a restart, and
// afterwards has nothing left to ask about. While it works, choosing it again offers Stop.
func TestUIFindMissingArt(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	withLibrary(t, a) // Alpha has a picture; Beta and Gamma have none; no game has a marquee
	srv := fakeSGDB(t)
	orig := srv.Config.Handler
	hold := make(chan struct{})
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/autocomplete/Beta": // SteamGridDB knows Beta, with a hero, a logo and a wide picture
			w.Write([]byte(`{"success":true,"data":[{"id":1,"name":"Beta"}]}`))
			return
		case "/search/autocomplete/Gamma": // the last game waits here until the test has seen Stop offered
			<-hold
		}
		orig.ServeHTTP(w, r)
	})
	smallOf := func(label string) string {
		return `(() => { const x = ` + jsButtons + `.find(x => ` + jsLabel + `(x) === '` + label + `'); const s = x && x.querySelector('small'); return s ? s.textContent : '' })()`
	}
	small := smallOf("Find Missing Art")
	paste := func(text string) {
		b.eval(`(() => { const d = new DataTransfer(); d.setData('text', ` + strconv.Quote(text) + `); document.dispatchEvent(new ClipboardEvent('paste', { clipboardData: d, bubbles: true, cancelable: true })) })()`)
	}
	entered := `(document.querySelector('#overlays .query') || {}).textContent`
	said := `((document.querySelector('#overlays .dialog p.sub') || {}).textContent || '')` // in brackets: it is compared and searched below

	b.open(url)
	b.until("the three games to show", `document.querySelectorAll('#grid .tile').length === 3`)
	b.eval(`document.querySelector('.side button[data-view=settings]').click()`)
	b.until("Settings to open", `document.querySelectorAll('#settings .set-tab').length === 5 && S.secShown === 0`)
	b.eval(`[...document.querySelectorAll('#settings .set-tab')].find(x => x.textContent === 'Games').click()`)
	// 2.6.1: with no key, Find Missing Art leads to the key screen. A pasted key is cleaned,
	// a key SteamGridDB refuses is not saved, and one it accepts is saved and gone from the page.
	b.until("it to want a key", small+` === 'needs a key' && `+smallOf("SteamGridDB Key")+` === 'none'`)
	b.press("Find Missing Art")
	b.untilDialog("Find Missing Art")
	if got := b.eval(`document.querySelector('#overlays .dialog').textContent`); strings.Contains(fmt.Sprint(got), ".txt") {
		t.Fatalf("the note still sends the owner off to name a file: %v", got)
	}
	b.press("Enter the Key")
	b.untilDialog("SteamGridDB Key")
	// a real keyboard types straight in: letters and digits only, Backspace takes one off
	b.eval(`for (const k of ['A', '1', '-', ' ', 'z', 'Backspace']) window.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }))`)
	b.until("what was typed", entered+` === 'A1' && `+said+` === '2 of 32 characters'`)
	paste(" \"bad00123456789abcdef0123456789ab\"\r\n")
	b.until("the pasted key, cleaned", entered+` === 'bad00123456789abcdef0123456789ab' && `+said+` === '32 of 32 characters'`)
	b.press("Save")
	b.until("the refusal", said+`.includes('did not accept')`)
	if exists(a.p(sgdbKeyFile)) {
		t.Fatal("a refused key was saved")
	}
	paste(goodKey)
	b.until("the new key in place of the old", entered+` === '`+goodKey+`'`)
	b.press("Save")
	b.until("the key screen to close and say so", `!S.stack.length && document.querySelector('#toast').textContent === 'Key saved'`)
	if k, _ := os.ReadFile(a.p(sgdbKeyFile)); strings.TrimSpace(string(k)) != goodKey {
		t.Fatalf("the key file holds %q", k)
	}
	if got := fmt.Sprint(b.eval(`document.documentElement.outerHTML.includes('` + goodKey + `')`)); got != "false" {
		t.Fatal("the key is still on the page after saving")
	}
	b.until("the key to show as saved", smallOf("SteamGridDB Key")+` === 'saved'`)
	if asked("good0123") {
		t.Fatal("the key went out in an address")
	}
	b.until("what there is to look up", small+` === '3 marquees, 2 pictures to look up'`)
	b.press("Find Missing Art")
	b.untilDialog("Find Missing Art?")
	b.press("Cancel")
	b.until("the question to close", `!S.stack.length`)
	if asked("findart?go") {
		t.Fatal("Cancel started the lookup")
	}
	b.press("Find Missing Art")
	b.untilDialog("Find Missing Art?")
	b.press("Find Art")
	b.until("it to say it is working", small+` === 'working'`)
	b.press("Find Missing Art")
	b.untilDialog("Find Missing Art")
	if !b.hasButton("Stop") {
		t.Fatalf("no Stop while it works: %v", b.screen())
	}
	b.press("Keep Looking")
	b.until("the question to close", `!S.stack.length`)
	close(hold)
	b.until("it to say what it found", `document.querySelector('#toast').textContent === 'Found 1 marquee and 1 picture'`)
	b.until("nothing left to look up", small+` === 'nothing to look up'`)
	a.mu.RLock()
	var beta *Game
	for _, g := range a.games {
		if g.Title == "Beta" {
			beta = g
		}
	}
	a.mu.RUnlock()
	if beta == nil || !strings.HasPrefix(beta.Marquee, a.foundRoot()) || !strings.HasPrefix(beta.Image, a.foundRoot()) {
		t.Fatalf("Beta did not take the art that was found: %+v", beta)
	}
	b.clean()
}

// The update notice (2.2.0): shown once when a newer version is found, Later puts it off
// for good, and Settings keeps the button.
func TestUIUpdateNotice(t *testing.T) {
	b := openBrowser(t)
	t.Setenv("JOLLYCADE_FAKE_UPDATE", "1") // off Windows, Jollycade only offers to update itself with this set
	a, url := uiApp(t)
	withLibrary(t, a)
	rel := newFakeRelease(t, "99.0.0", fakeExe("new"))
	a.cfg.UpdateURL = rel.srv.URL
	b.open(url)
	b.until("the games", `document.querySelectorAll('#grid .tile').length === 3`)
	if _, err := a.checkUpdate(); err != nil {
		t.Fatal(err)
	}
	b.untilDialog("Update to Jollycade 99.0.0?")
	b.press("Later")
	b.until("the notice to close", `!S.stack.length`)
	a.stMu.Lock()
	told := a.st.UpdateTold
	a.stMu.Unlock()
	if told != "99.0.0" {
		t.Fatalf("the notice was not remembered: %q", told)
	}
	b.open(url)
	b.until("the games", `document.querySelectorAll('#grid .tile').length === 3`)
	time.Sleep(400 * time.Millisecond)
	if d := b.dialog(); d != "" {
		t.Fatalf("the notice came back after Later: %q", d)
	}
	b.eval(`document.querySelector('.side button[data-view=settings]').click()`)
	// Accept the same update from Settings. Only starting the new process is stubbed.
	exe := a.p("Jollycade.exe")
	if err := os.WriteFile(exe, []byte("MZold"), 0o755); err != nil {
		t.Fatal(err)
	}
	started := make(chan string, 1)
	oldSelf, oldRun := selfExe, relaunch
	selfExe, relaunch = func() (string, error) { return exe, nil }, func(p string) { started <- p }
	t.Cleanup(func() { selfExe, relaunch = oldSelf, oldRun })
	b.press("Update to 99.0.0")
	b.untilDialog("Update to Jollycade 99.0.0?")
	b.press("Update")
	select {
	case p := <-started:
		if p != exe {
			t.Fatalf("restarted %q instead of %q", p, exe)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("accepting the update did not restart Jollycade")
	}
	if data, err := os.ReadFile(exe); err != nil || !strings.HasPrefix(string(data), "MZnew") {
		t.Fatalf("the update did not replace the old executable: %v", err)
	}
	b.clean()
}

// A game running, as the page sees it: the pause menu opens and Escape does not close it
// (#28: the Exit button sends Escape on some cabinets), and the screen behind the game
// offers Show Game and Close Game only (#29).
func TestUIGameSession(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	withLibrary(t, a)
	b.open(url)
	b.until("the games", `document.querySelectorAll('#grid .tile').length === 3`)
	var g *Game
	for _, x := range a.games {
		if x.Title == "Alpha" {
			g = x
		}
	}
	info := map[string]any{"id": g.ID, "title": "Alpha", "sys": "NES", "emu": "retroarch", "menu": false}
	a.emit("session", map[string]any{"state": "running", "session": info})
	b.until("the page to know a game runs", `S.session && S.session.title === 'Alpha'`)
	a.emit("menu", map[string]any{"open": true, "session": info, "states": []any{}})
	b.untilDialog("Paused")
	for _, want := range []string{"Return to Game", "Exit Game"} {
		if !b.hasButton(want) {
			t.Fatalf("the pause menu has no %q: %v", want, b.screen())
		}
	}
	time.Sleep(500 * time.Millisecond) // past the moment the menu ignores input
	b.key("Escape")
	time.Sleep(300 * time.Millisecond)
	if d := b.dialog(); d != "Paused" || asked("api/session?cmd=resume") {
		t.Fatalf("Escape resumed the game from the pause menu (dialog now %q)", d)
	}
	a.emit("menu", map[string]any{"open": false})
	b.until("the screen behind the game", `S.stack.length === 1 && S.stack[0].name === 'playing'`)
	if !b.hasButton("Show Game") || !b.hasButton("Close Game") || b.hasButton("Pause Menu") {
		t.Fatalf("the screen behind the game: %v", b.screen())
	}
	b.key("Escape")
	time.Sleep(200 * time.Millisecond)
	if n, _ := b.eval(`S.stack.length`).(float64); n != 1 || asked("api/session") {
		t.Fatal("Escape did something on the screen behind the game")
	}
	a.emit("session", map[string]any{"state": "ended", "id": g.ID})
	b.until("the game's screens to go", `!S.session && !S.stack.length`)
	b.clean()
}

// A cabinet with no games yet (setup done, empty ROM folder): every screen still opens.
// Settings > Emulators and the Systems view walk the list of systems, which went out as
// null when there were none.
func TestUIEmptyLibrary(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	a.st.Setup = true
	b.open(url)
	b.until("the empty-library message", `!document.querySelector('#empty').hidden`)
	for _, view := range []string{"systems", "ctl", "cols", "fav", "recent", "all"} {
		b.eval(`document.querySelector('.side button[data-view=` + view + `]').click()`)
		b.until("the "+view+" view", `S.view === `+jsString(view))
		time.Sleep(150 * time.Millisecond)
	}
	b.eval(`document.querySelector('.side button[data-view=settings]').click()`)
	b.until("Settings to open", `document.querySelectorAll('#settings .set-tab').length === 5 && S.secShown === 0`)
	for _, sec := range [][2]string{{"Screensavers", "savers"}, {"Games", "games"}, {"Emulators", "emus"}, {"Controller", "pad"}, {"General", "general"}} {
		b.eval(`[...document.querySelectorAll('#settings .set-tab')].find(x => x.textContent === ` + jsString(sec[0]) + `).click()`)
		b.until("Settings > "+sec[0], `document.querySelector('#settings .set-pane').dataset.sec === `+jsString(sec[1])+` && S.secShown === S.setSec`)
	}
	b.clean()
}

// Choose Art (2.7.0) from a game's page: the art on the disk shows at once, the online
// look adds SteamGridDB's, a picture is chosen with one press and shows on the game's page,
// and the entry marked Automatic takes the choice out again.
func TestUIChooseArt(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	withLibrary(t, a)
	srv := fakeSGDB(t)
	orig := srv.Config.Handler
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search/autocomplete/Beta" {
			w.Write([]byte(`{"success":true,"data":[{"id":1,"name":"Beta"}]}`))
			return
		}
		orig.ServeHTTP(w, r)
	})
	os.WriteFile(a.p(sgdbKeyFile), []byte(goodKey), 0o644)
	// a preview the page has stopped waiting for is still being fetched: let it finish
	// before the stand-in SteamGridDB above is taken down (cleanups run last one first)
	t.Cleanup(func() {
		b.eval(`document.querySelectorAll('#overlays .artc img').forEach(i => i.removeAttribute('src'))`)
		a.pickWG.Wait()
	})
	beta := gameNamed(t, a, "Beta")
	cards := func(kind string) string {
		return `[...document.querySelectorAll('#overlays .artrow.` + kind + ` .artc')]`
	}
	labels := func(kind string) string {
		return cards(kind) + `.map(x => x.querySelector('small').textContent).join(' | ')`
	}
	shot := func(name string) { // kept when JOLLYCADE_SHOTS names a folder, for a look by eye
		if dir := os.Getenv("JOLLYCADE_SHOTS"); dir != "" {
			var r struct{ Data string }
			json.Unmarshal(b.call("Page.captureScreenshot", map[string]any{"format": "png"}), &r)
			d, _ := base64.StdEncoding.DecodeString(r.Data)
			os.WriteFile(filepath.Join(dir, name), d, 0o644)
		}
	}

	b.open(url)
	b.until("the three games to show", `document.querySelectorAll('#grid .tile').length === 3`)
	b.eval(`openDetail(` + jsString(beta.ID) + `)`)
	b.until("Beta's page", `S.stack.length === 1 && S.stack[0].name === 'detail'`)
	b.press("Choose Art")
	b.untilDialog("Choose Art")
	b.until("the online look to finish", `!!document.querySelector('#overlays .artpick') && `+cards("images")+`.length === 2 && `+cards("marquees")+`.length === 3`)
	b.until("the previews to load", `[...document.querySelectorAll('#overlays .artc img')].length === 5 && [...document.querySelectorAll('#overlays .artc img')].every(i => i.complete && i.naturalWidth > 0)`)
	if got := b.eval(labels("images")); got != "SteamGridDB | SteamGridDB" {
		t.Fatalf("tile pictures on offer: %v", got)
	}
	shot("chooseart-1.png")
	// the stick moves by rows: down from the first tile picture lands on the first marquee
	b.eval(`select(S.stack[1], ` + cards("images") + `[0])`)
	b.key("ArrowRight")
	b.key("ArrowDown")
	if got := b.eval(`S.stack[1].cur === ` + cards("marquees") + `[1]`); got != true {
		t.Fatalf("down from the second tile picture did not land on the second marquee: %v", b.eval(`S.stack[1].cur.outerHTML.slice(0, 120)`))
	}
	b.eval(cards("images") + `[0].click()`)
	b.until("it to say the picture is chosen", `document.querySelector('#toast').textContent === 'Tile Picture chosen'`)
	b.until("the choice to show in the list", labels("images")+`.startsWith('Your choice · showing now')`)
	if got := fmt.Sprint(b.eval(labels("images"))); !strings.Contains(got, "No picture · Automatic") || !strings.Contains(got, "SteamGridDB") {
		t.Fatalf("after choosing, the list should keep the online pictures and offer Automatic: %v", got)
	}
	if !exists(filepath.Join(a.chosenRoot(), "nes", "images", "Beta.png")) {
		t.Fatal("the choice was not saved")
	}
	shot("chooseart-2.png")
	b.press("Done")
	b.until("Beta's page to show the new picture", `S.stack.length === 1 && S.stack[0].name === 'detail' && !!document.querySelector('#overlays .detail .media img') && document.querySelector('#overlays .detail .media img').src.includes('&r=')`)
	b.until("the picture to load", `(i => i.complete && i.naturalWidth === 920)(document.querySelector('#overlays .detail .media img'))`)
	// and back to automatic
	b.press("Choose Art")
	b.untilDialog("Choose Art")
	b.until("the list", cards("images")+`.length >= 2`)
	b.eval(cards("images") + `.find(x => x.querySelector('small').textContent.includes('Automatic')).click()`)
	b.until("it to say so", `document.querySelector('#toast').textContent === 'Tile Picture: back to automatic'`)
	if exists(filepath.Join(a.chosenRoot(), "nes", "images", "Beta.png")) || gameNamed(t, a, "Beta").Image != "" {
		t.Fatal("Automatic left the choice in place")
	}
	// no preview still on its way when the stand-in SteamGridDB is taken down
	b.until("the previews to settle", `[...document.querySelectorAll('#overlays .artc img')].every(i => i.complete)`)
	b.press("Done")
	b.until("Beta's page again", `S.stack.length === 1 && S.stack[0].name === 'detail'`)
	b.clean()
}

// 2.8.0: Cabinet Lights, from finding the controller to a color and an effect, worked the
// way an owner works it, against a radio that only records what it is sent.
func TestUICabinetLights(t *testing.T) {
	b := openBrowser(t)
	f := withFakeBLE(t)
	a, url := uiApp(t)
	withLibrary(t, a)
	f.devs = []bleDevice{{"Kitchen Speaker", 0x1, -40}, {"ELK-BLEDOM", 0xbe1600000002, -55}}
	smallOf := func(label string) string {
		return `(() => { const x = [...document.querySelectorAll('#overlays .dialog button')].find(x => x.querySelector('.lbl') && x.querySelector('.lbl').textContent === '` + label + `'); const s = x && x.querySelector('small'); return s ? s.textContent : '' })()`
	}
	b.open(url)
	b.until("the games to show", `document.querySelectorAll('#grid .tile').length === 3`)
	b.eval(`document.querySelector('.side button[data-view=settings]').click()`)
	b.until("Settings to open", `document.querySelectorAll('#settings .set-tab').length === 5 && S.secShown === 0`)
	// the keyboard's own shortcuts, on screen
	b.press("Keyboard Lights")
	b.untilDialog("Keyboard Lights")
	if got := fmt.Sprint(b.eval(`document.querySelector('#overlays .dialog').textContent`)); !strings.Contains(got, "Fn + K") || !strings.Contains(got, "on the keyboard itself") {
		t.Fatalf("Keyboard Lights says: %s", got)
	}
	b.press("Done")
	// nothing set up: it explains, looks, and lists only what it knows as lights
	b.press("Cabinet Lights")
	b.untilDialog("Cabinet Lights")
	b.press("Find the Lights")
	b.untilDialog("Choose Your Lights")
	if got := fmt.Sprint(b.eval(`document.querySelector('#overlays .dialog').textContent`)); strings.Contains(got, "Speaker") {
		t.Fatalf("a speaker was offered as lights: %s", got)
	}
	b.press("ELK-BLEDOM")
	b.until("the lights page", `(document.querySelector('#overlays .dialog p.sub') || {}).textContent === 'ELK-BLEDOM' && `+smallOf("Controller Type")+` === 'ELK-BLEDOM'`)
	b.press("Color")
	b.untilDialog("Color")
	b.press("Purple")
	b.until("the color to be sent and shown", smallOf("Color")+` === 'Purple'`)
	if got := strings.Join(f.take(), " "); got != "fff3:7e0004f00001ff00ef fff3:7e0005038000ff00ef" {
		t.Fatalf("Purple wrote %s", got)
	}
	b.press("Effect")
	b.untilDialog("Effect")
	b.press("Blink Red")
	b.until("the effect to be shown", smallOf("Effect")+` === 'Blink Red' && `+smallOf("Color")+` === ''`)
	b.press("Turn Off")
	b.until("it to be off", smallOf("Turn On")+` === 'off'`)
	if got := f.take(); len(got) != 3 || got[2] != "fff3:7e0004000000ff00ef" {
		t.Fatalf("the effect and Turn Off wrote %v", got)
	}
	// lights that stop answering: said, and the page stays as it was
	f.mu.Lock()
	f.fail = 5
	f.mu.Unlock()
	b.press("Turn On")
	b.until("it to say the lights did not answer", `(document.querySelector('.toast') || {}).textContent.includes('did not answer') && `+smallOf("Turn On")+` === 'off'`)
	b.press("Forget These Lights")
	b.untilDialog("Forget These Lights?")
	b.press("Forget")
	b.until("the dialogs to close", `!document.querySelector('#overlays .dialog')`)
	for end := time.Now().Add(5 * time.Second); a.lightState().Addr != ""; time.Sleep(20 * time.Millisecond) { // the page closes as it asks
		if time.Now().After(end) {
			t.Fatalf("still set up after Forget: %+v", a.lightState())
		}
	}
}

// Guidebook (2.9.0) from a game's page: the Internet Archive is asked, one is fetched and
// opened to read, Save makes it the game's guidebook and the page offers Read Guidebook
// from then on; Find Another and Remove undo it, and other words can be searched for.
func TestUIGuidebook(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	withLibrary(t, a)
	newFakeIA(t)
	beta := gameNamed(t, a, "Beta")
	shot := func(name string) { // kept when JOLLYCADE_SHOTS names a folder, for a look by eye
		if dir := os.Getenv("JOLLYCADE_SHOTS"); dir != "" {
			var r struct{ Data string }
			json.Unmarshal(b.call("Page.captureScreenshot", map[string]any{"format": "png"}), &r)
			d, _ := base64.StdEncoding.DecodeString(r.Data)
			os.WriteFile(filepath.Join(dir, name), d, 0o644)
		}
	}
	rows := `[...document.querySelectorAll('#overlays .guide-list .btn .lbl')].map(x => x.textContent).join(' | ')`
	onPage := `S.stack.length === 1 && S.stack[0].name === 'detail'`

	b.open(url)
	b.until("the three games to show", `document.querySelectorAll('#grid .tile').length === 3`)
	b.eval(`openDetail(` + jsString(beta.ID) + `)`)
	b.until("Beta's page", onPage)
	if b.hasButton("Read Guidebook") {
		t.Fatal("Read Guidebook is offered before there is one")
	}
	b.press("Guidebook")
	b.untilDialog("Find a Guidebook")
	b.until("the list", rows+`.startsWith('Beta (USA) | Beta (Japan) | Beta (en) | Beta Player')`)
	if got := b.eval(rows); got != "Beta (USA) | Beta (Japan) | Beta (en) | Beta Player's Guide (1990) | Beta OST | Search Other Words | Close" {
		t.Fatalf("the list: %v", got)
	}
	if got := b.eval(`document.querySelector('#overlays .guide-list .btn small').textContent`); got != "NES Manuals, Internet Archive · 1 KB" {
		t.Fatalf("under the first: %v", got)
	}
	// the stick walks the list from the top
	b.key("ArrowDown")
	if got := b.eval(`S.stack[1].cur.querySelector('.lbl').textContent`); got != "Beta (Japan)" {
		t.Fatalf("down from the first landed on %v", got)
	}
	shot("guidebook-1.png")
	b.press("Beta (USA)")
	b.untilDialog("Guidebook")
	// drawn on the page itself, whole and inside the reader: no browser PDF viewer in a frame
	b.until("the reader to draw the cover", `document.querySelectorAll('#overlays .man-stage canvas').length === 1 && document.querySelector('#overlays .man-page').textContent === 'Page 1 of 4'`)
	if got := b.eval(`(() => { const s = document.querySelector('#overlays .man-stage').getBoundingClientRect(), c = document.querySelector('#overlays .man-stage canvas').getBoundingClientRect(); return !document.querySelector('#overlays iframe') && c.height > s.height - 2 && c.height <= s.height + 1 && c.width <= s.width && c.top >= s.top - 1 })()`); got != true {
		t.Fatal("the cover is not fitted to the reader")
	}
	if !asked("/guide?id=") {
		t.Fatal("the reader did not ask for the fetched copy")
	}
	if exists(a.guideFile(beta)) {
		t.Fatal("looking saved it")
	}
	shot("guidebook-2.png")
	b.press("Save")
	b.until("it to say so", `document.querySelector('#toast').textContent === 'Guidebook saved'`)
	b.until("Beta's page to offer Read Guidebook", onPage+` && `+jsButtons+`.some(x => `+jsLabel+`(x) === 'Read Guidebook')`)
	if string(mustRead(t, a.guideFile(beta))) != string(fakePDF) {
		t.Fatal("the guidebook was not saved")
	}
	if b.hasButton("Guidebook") {
		t.Fatal("the page still offers to find one")
	}

	// read it, find another, and take the saved one away
	b.press("Read Guidebook")
	b.untilDialog("Guidebook")
	b.until("the reader to draw the saved one", `document.querySelectorAll('#overlays .man-stage canvas').length === 1 && document.querySelector('#overlays .man-page').textContent === 'Page 1 of 4'`)
	// Turning a page puts one finished view in place of another: from the press to the new
	// pages there is never an empty reader, a frame, or the cover again. Watched every frame.
	b.eval(`window.seen = []; window.watch = () => { const st = document.querySelector('#overlays .man-stage'); if (!st) return; seen.push(st.querySelectorAll('canvas').length + ':' + document.querySelector('#overlays .man-page').textContent + ':' + !!document.querySelector('#overlays iframe')); requestAnimationFrame(watch) }; watch()`)
	b.press("Next Page")
	b.until("the open booklet", `document.querySelectorAll('#overlays .man-stage canvas').length === 2 && document.querySelector('#overlays .man-page').textContent === 'Pages 2 and 3 of 4'`)
	if got := b.eval(`(() => { const s = document.querySelector('#overlays .man-stage').getBoundingClientRect(); return [...document.querySelectorAll('#overlays .man-stage canvas')].every(c => { const r = c.getBoundingClientRect(); return r.height > s.height - 2 && r.left >= s.left - 1 && r.right <= s.right + 1 }) })()`); got != true {
		t.Fatal("the two pages are not fitted side by side")
	}
	shot("guidebook-3.png")
	// the page buttons say which panel buttons turn pages too
	if got := b.eval(`[...document.querySelectorAll('#overlays .man-btns .btn')].map(x => x.querySelector('.lbl').textContent + '=' + (x.querySelector('.pkey') ? x.querySelector('.pkey').textContent : '')).join(' ')`); got != "Previous Page=LB Next Page=RB Find Another= Close=" {
		t.Fatalf("the reader's buttons: %v", got)
	}
	b.key("]") // RB
	b.until("RB to turn to the last page", `document.querySelector('#overlays .man-page').textContent === 'Page 4 of 4'`)
	b.key("[") // LB
	b.until("LB to turn back", `document.querySelector('#overlays .man-page').textContent === 'Pages 2 and 3 of 4'`)
	b.key("PageDown") // the bumpers turn pages too
	b.until("the last page", `document.querySelector('#overlays .man-page').textContent === 'Page 4 of 4'`)
	b.press("Next Page") // nothing after the last
	b.key("PageUp")
	b.until("back a view", `document.querySelector('#overlays .man-page').textContent === 'Pages 2 and 3 of 4'`)
	if got := fmt.Sprint(b.eval(`[...new Set(seen)].join(' | ')`)); strings.Contains(got, "0:") || strings.Contains(got, "true") || strings.Contains(got, "Opening") {
		t.Fatalf("while pages were turned the reader showed: %s", got)
	}
	b.press("Find Another")
	b.untilDialog("Find a Guidebook")
	b.press("Remove Saved Guidebook")
	b.untilDialog("Remove the Saved Guidebook?")
	b.press("Remove")
	b.until("Beta's page to offer Guidebook again", onPage+` && `+jsButtons+`.some(x => `+jsLabel+`(x) === 'Guidebook')`)
	if exists(a.guideFile(beta)) {
		t.Fatal("Remove left the guidebook in place")
	}

	// other words, typed on a keyboard
	b.press("Guidebook")
	b.untilDialog("Find a Guidebook")
	b.until("the list", rows+`.startsWith('Beta (USA)')`)
	b.press("Search Other Words")
	b.untilDialog("Search for a Guidebook")
	for _, k := range "legend alpha" {
		b.key(string(k))
	}
	b.key("Enter")
	b.untilDialog("Find a Guidebook")
	b.until("the list for the typed words", rows+` === 'Legend of Alpha, The (USA) | Search Other Words | Close'`)
	if got := b.eval(`[...document.querySelectorAll('#overlays .guide-list .btn')].find(x => x.querySelector('.lbl').textContent === 'Search Other Words').querySelector('small').textContent`); got != "legend alpha" {
		t.Fatalf("the words searched for: %v", got)
	}
	b.press("Close")
	b.until("Beta's page", onPage)
	b.clean()
}

// The mouse wheel in a long list (2.9.1): a notch glides the list one whole row and it stays
// there. Before, the list scrolled freely and was then pulled to the nearest row, which
// was back where it started whenever a notch was under half a row.
func TestUIWheelScroll(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	roms := filepath.Join(filepath.Dir(a.dir), "roms")
	for i := 0; i < 120; i++ {
		p := filepath.Join(roms, "nes", fmt.Sprintf("Game %03d.nes", i))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("rom"), 0o644)
	}
	a.cfg.RomRoots = []string{roms}
	games, unk := a.scanRoots([]string{roms}, nil)
	a.setGames(games, unk)
	a.st.Setup = true
	b.open(url)
	b.until("the list", `document.querySelectorAll('#grid .tile').length > 8 && S.rowH > 0`)
	wheel := func(dy int) {
		b.eval(fmt.Sprintf(`scroller.dispatchEvent(new WheelEvent('wheel', {deltaY: %d, bubbles: true, cancelable: true}))`, dy))
	}
	b.eval(`window.tops = []; (function w() { tops.push(scroller.scrollTop); requestAnimationFrame(w) })()`)
	settled := func(rows int) string {
		// within a pixel: a browser keeps the list on whole screen pixels, which are not whole page pixels at every zoom
		return fmt.Sprintf(`wheelTo === null && Math.abs(scroller.scrollTop - Math.round(%d * S.rowH)) < 1`, rows)
	}
	// A layout that lands just after the page opens (fonts, the first pictures) puts the list
	// back on the selected tile and drops a glide under way: seen on CI as the list still at
	// the top with nothing pending. That is start-up, not the wheel, so the notch is given again.
	wheel(100)
	again := time.Now().Add(1500 * time.Millisecond)
	for end := time.Now().Add(8 * time.Second); b.eval(settled(1)) != true; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(again) && b.eval(`wheelTo === null && scroller.scrollTop === 0`) == true {
			wheel(100)
			again = time.Now().Add(1500 * time.Millisecond)
		}
		if time.Now().After(end) {
			t.Fatalf("one notch did not land one row down: %v", b.eval(`JSON.stringify({top: scroller.scrollTop, rowH: S.rowH, wheelTo, wheelSum, max: scroller.scrollHeight - scroller.clientHeight, dpr: devicePixelRatio, tops: tops.slice(-6), n: tops.length})`))
		}
	}
	time.Sleep(400 * time.Millisecond) // the old settle came 160 ms after the last movement
	if got := b.eval(settled(1)); got != true {
		t.Fatalf("the list did not stay on the row: at %v of row height %v", b.eval(`scroller.scrollTop`), b.eval(`S.rowH`))
	}
	wheel(100)
	wheel(100)
	wheel(100)
	b.until("three more notches to land three rows on", settled(4))
	if got := b.eval(`tops.every((v, i) => i === 0 || v >= tops[i - 1] - 0.5)`); got != true {
		t.Fatalf("the list moved backwards on the way down: %v", b.eval(`tops.filter((v, i) => i === 0 || v !== tops[i - 1]).map(Math.round).join(' ')`))
	}
	wheel(-100)
	b.until("a notch back up", settled(3))
	// the stick still works after the wheel, and takes over from it
	wheel(100)
	b.key("ArrowDown")
	b.until("the stick's move to settle", `wheelTo === null`)
	b.clean()
}

// Shift and a letter on a keyboard jumps to that letter in a list of games, and does
// nothing anywhere else: not in Search, where it types, and not over a running game.
func TestUIShiftLetter(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	roms := filepath.Join(filepath.Dir(a.dir), "roms")
	for _, n := range []string{"1942", "Alpha", "Avenger", "Mario", "Metroid", "Rampage", "Fable", "Falcon"} {
		p := filepath.Join(roms, "nes", n+".nes")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("rom"), 0o644)
	}
	a.cfg.RomRoots = []string{roms}
	games, unk := a.scanRoots([]string{roms}, nil)
	a.setGames(games, unk)
	a.st.Setup = true
	b.open(url)
	b.until("the list", `S.rows.length === 8 && S.rowH > 0`)
	press := func(k, more string) {
		b.eval(fmt.Sprintf(`window.dispatchEvent(new KeyboardEvent('keydown', {key: '%s', bubbles: true, cancelable: true%s}))`, k, more))
	}
	on := func(what, want string) {
		t.Helper()
		if got := b.eval(`S.rows[S.sel][1] + ' ' + S.zone + ' ' + S.stack.length`); got != want {
			t.Fatalf("%s: on %q, want %q", what, got, want)
		}
	}
	const shift = `, shiftKey: true`
	press("M", shift)
	on("Shift+M", "Mario grid 0")
	press("A", shift)
	on("Shift+A only moves, it does not open the game", "Alpha grid 0")
	press("f", shift) // Caps Lock on
	on("Shift+F with Caps Lock", "Fable grid 0")
	press("P", shift)
	on("a letter with no games goes to the next that has one", "Rampage grid 0")
	press("Z", shift)
	on("nothing from the letter on", "Rampage grid 0")
	press("M", "")
	press("M", shift+`, ctrlKey: true`)
	on("M alone, and Ctrl+Shift+M", "Rampage grid 0")
	b.eval(`S.zone = 'side'; applyFocus()`)
	press("A", shift)
	on("from the side menu", "Alpha grid 0")
	if asked("api/fav") {
		t.Fatal("Shift+F changed a favorite")
	}

	press("/", "")
	press("M", shift)
	if got := b.eval(`document.querySelector('.query').textContent`); got != "m" {
		t.Fatalf("Shift+M in Search typed %q", got)
	}
	on("Search", "Alpha grid 1")
	b.eval(`popOverlay(S.stack[S.stack.length - 1])`)

	b.eval(`S.session = {title: 'Alpha'}; showPlaying('Alpha', '', true)`)
	press("M", shift)
	on("over a running game", "Alpha grid 1")
	b.clean()
}

// A PC that never had Polycade (3.3.0): the menu names no Polycade, offers none of its gallery or
// its keyboard's shortcuts, and has Jollycade's own screensavers to pick from and play. A Polycade
// keeps the Polycade wording.
func TestUIPCCabinet(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	a.cfg.Cabinet = "pc"
	withLibrary(t, a)
	b.open(url)
	b.until("the games", `document.querySelectorAll('#grid .tile').length === 3`)
	if v, _ := b.eval(`S.boot.polycade`).(bool); v {
		t.Fatal("the page was told this PC is a Polycade")
	}
	// a system with no picture gets its drawing on a color of its own
	b.eval(`document.querySelector('.side button[data-view=systems]').click()`)
	b.until("drawn system tiles", `document.querySelectorAll('#grid .tile .art.gen svg').length === 2 && [...document.querySelectorAll('#grid .tile .art.gen')].every(x => x.style.getPropertyValue('--h') !== '')`)

	b.eval(`document.querySelector('.side button[data-view=settings]').click()`)
	b.until("Settings to open", `document.querySelectorAll('#settings .set-tab').length === 5 && S.secShown === 0`)
	said := ""
	for _, sec := range [][2]string{{"General", "general"}, {"Emulators", "emus"}, {"Controller", "pad"}, {"Screensavers", "savers"}} {
		b.eval(`[...document.querySelectorAll('#settings .set-tab')].find(x => x.textContent === ` + jsString(sec[0]) + `).click()`)
		b.until("Settings > "+sec[0], `document.querySelector('#settings .set-pane').dataset.sec === `+jsString(sec[1])+` && S.secShown === S.setSec`)
		txt, _ := b.eval(`document.querySelector('#settings').innerText`).(string)
		if strings.Contains(txt, "Polycade") {
			t.Fatalf("Settings > %s speaks of Polycade on a PC:\n%s", sec[0], txt)
		}
		said += txt
		if sec[1] == "general" && b.hasButton("Keyboard Lights") {
			t.Fatal("the Polycade keyboard's shortcuts are offered on a PC")
		}
	}
	if !strings.Contains(said, "set up for a PC cabinet") {
		t.Fatalf("About does not say what this was set up as:\n%s", said)
	}
	// the gallery: Jollycade Mix and the five scenes, each a drawn still; the one in focus moves
	b.until("six drawn tiles", `document.querySelectorAll('#settings .stile canvas').length === 6`)
	b.until("a still frame in a tile", `(() => { const c = document.querySelectorAll('#settings .stile canvas')[2], d = c.getContext('2d').getImageData(0, 0, c.width, c.height).data; let n = 0; for (let i = 0; i < d.length; i += 16) if (d[i] + d[i+1] + d[i+2] > 90) n++; return n > 50 })()`)
	b.eval(`[...document.querySelectorAll('#settings .stile')].find(x => x.querySelector('.t').textContent === 'Neon Grid').click()`)
	b.until("Neon Grid to be in use", `[...document.querySelectorAll('#settings .stile')].some(x => x.querySelector('.t').textContent === 'Neon Grid' && x.querySelector('.sbadge'))`)
	a.stMu.Lock()
	mode, scene := a.st.SaverMode, a.st.SaverScene
	a.stMu.Unlock()
	if mode != "scene" || scene != "grid" {
		t.Fatalf("picked Neon Grid, saved %q %q", mode, scene)
	}
	// and it plays: a canvas over the whole screen with a picture on it, gone at the first key
	b.eval(`startSaver(); 0`)
	b.until("the scene to be drawn", `(() => { const c = document.querySelector('.saver canvas.scene'); if (!c || c.width < 300) return false; const d = c.getContext('2d').getImageData(0, 0, c.width, c.height).data; let n = 0; for (let i = 0; i < d.length; i += 64) if (d[i] + d[i+1] + d[i+2] > 90) n++; return n > 500 })()`)
	b.key("ArrowRight")
	b.until("the screensaver to end", `!document.querySelector('.saver')`)
	b.clean()

	// a Polycade: the same pages say Polycade, and its keyboard's shortcuts are there
	p, purl := uiApp(t)
	withLibrary(t, p)
	b.open(purl)
	b.until("the games", `document.querySelectorAll('#grid .tile').length === 3 && S.boot.polycade === true`)
	b.eval(`document.querySelector('.side button[data-view=settings]').click()`)
	b.until("Settings to open", `document.querySelectorAll('#settings .set-tab').length === 5 && S.secShown === 0`)
	b.until("the Polycade wording", `document.querySelector('#settings').innerText.includes('set up for a Polycade')`)
	if !b.hasButton("Keyboard Lights") {
		t.Fatalf("a Polycade lost Keyboard Lights: %v", b.screen())
	}
	b.clean()
}
