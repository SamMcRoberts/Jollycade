package main

import (
	"crypto/rand"
	"embed"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

//go:embed ui
var uiFS embed.FS

const version = "3.5.1"

type Config struct {
	RomRoots         []string          `json:"romRoots"`
	RetroArchDir     string            `json:"retroarchDir"`
	MameDir          string            `json:"mameDir"`
	OpenBORExe       string            `json:"openborExe"`
	EmulatorTags     map[string]string `json:"emulatorTags,omitempty"` // which release of each standalone emulator is installed
	EmulatorExes     map[string]string `json:"emulatorExes,omitempty"` // standalone emulators (pcsx2, rpcs3, eden): where each one's program was installed
	ImportFrom       string            `json:"importEmulatorsFrom"`
	PolycadeAPI      string            `json:"polycadeApi,omitempty"`
	Cabinet          string            `json:"cabinet,omitempty"`          // "polycade" or "pc": overrides what was found at first run (kind.go)
	UpdateURL        string            `json:"updateUrl,omitempty"`        // where release/latest.json and the zips are read from, when not Jollycade's own repository
	NoMarqueeDisplay bool              `json:"noMarqueeDisplay,omitempty"` // never open a window on a second display
	Fullscreen       bool              `json:"fullscreen"`
	CoreURL          string            `json:"coreDownloadUrl"`
	RetroArchURL     string            `json:"retroarchDownloadUrl"`
	FolderMap        map[string]string `json:"folderSystems"`                  // full folder path (lower case) -> system id
	NoPC             bool              `json:"skipPcStores"`                   // true: do not list Steam, Xbox and GOG games
	NoPolycadeList   bool              `json:"skipPolycadeGameList,omitempty"` // true: do not take titles and art from Polycade's game list
	ArtFolder        string            `json:"artFolder,omitempty"`            // the owner's own artwork, see artfolder.go
}

type PlayStat struct {
	N    int   `json:"n"`
	Last int64 `json:"last"`
	Secs int64 `json:"secs,omitempty"` // time played, counted from 2.0.0 on
}

type State struct {
	Fav      map[string]bool      `json:"fav"`
	Plays    map[string]*PlayStat `json:"plays"`
	AllVers  bool                 `json:"allVersions"`
	LastView string               `json:"lastView"`
	Setup    bool                 `json:"setupDone"`
	Art      bool                 `json:"downloadArt"`
	Mute     bool                 `json:"muteSounds"`
	SysSort  string               `json:"systemSort"`   // "" or "name" = A to Z, "games" = most games first
	Saver    int                  `json:"saverMinutes"` // 0 = default, -1 = off
	// which screensaver: "" = automatic, "polycade" = one from Polycade's gallery (SaverID),
	// "current" = what Polycade itself has now, "folder" = the user's own files, "games" = game previews
	SaverMode  string `json:"saverMode,omitempty"`
	SaverID    int    `json:"saverId,omitempty"`
	SaverTitle string `json:"saverTitle,omitempty"`
	SaverScene string `json:"saverScene,omitempty"`    // with saverMode "scene": one of Jollycade's own screensavers, "" for all of them in turn
	Cabinet    string `json:"cabinet,omitempty"`       // "polycade" or "pc", decided at first run (kind.go)
	Attract    bool   `json:"attractMode,omitempty"`   // when on, attract mode plays in place of the chosen screensaver
	NoMarq     bool   `json:"marqueeOff,omitempty"`    // the separate marquee display, when the cabinet has one
	MarqBorder bool   `json:"marqueeBorder,omitempty"` // a game's marquee gets a black border; without it the picture runs to the edges
	MarqID     int    `json:"marqueeSet,omitempty"`    // Polycade decal set shown on the marquee display while no game is up
	MarqTitle  string `json:"marqueeSetTitle,omitempty"`
	Fetched    bool   `json:"setsDownloaded,omitempty"` // every Polycade screensaver and marquee set has been downloaded once
	IconVer    string `json:"iconSeen,omitempty"`       // version whose icon Windows was last told about
	// 2.0.0
	HideGame     map[string]bool `json:"hiddenGames,omitempty"`
	HideSys      map[string]bool `json:"hiddenSystems,omitempty"`
	Beaten       map[string]bool `json:"beaten,omitempty"`
	Lock         string          `json:"lockCode,omitempty"`        // four stick moves, letters from "udlr"; "" = no lock
	Trackball    bool            `json:"trackball,omitempty"`       // a trackball or spinner moves through the menus
	MatchCtl     bool            `json:"matchController,omitempty"` // All Games keeps to the controller that is plugged in (controllers.go)
	Cheevos      bool            `json:"achievements,omitempty"`    // RetroAchievements in RetroArch
	CheevosHard  bool            `json:"achievementsHardcore,omitempty"`
	CRT          string          `json:"crtLook,omitempty"`      // "", "light" or "heavy"
	AttractSpeed string          `json:"attractSpeed,omitempty"` // "", "slow" or "fast"
	Detail       string          `json:"gameDetail,omitempty"`   // "" for auto, or fastest, fast, balanced, sharp (perf.go)
	TileFill     bool            `json:"tileFill,omitempty"`     // game tiles: the picture fills the tile, trimmed to fit
	TileMotion   string          `json:"tileMotion,omitempty"`   // moving tiles: "", "one" (the highlighted game) or "all"
	// 2.2.0
	NoUpdateCheck bool   `json:"updateCheckOff,omitempty"` // the weekly look for a newer Jollycade
	UpdateChecked int64  `json:"updateChecked,omitempty"`  // when it last looked (Unix time)
	UpdateTold    string `json:"updateTold,omitempty"`     // the newer version the notice was last shown for
	UpdatedFrom   string `json:"updatedFrom,omitempty"`    // set by an update, cleared at the next start
	Artcade       bool   `json:"artcade,omitempty"`        // Find Missing Art also looks in the Artcade collection
	FindRun       bool   `json:"findRun,omitempty"`        // a Find Missing Art lookup was under way: carried on at the next start
	// 2.8.0
	Lights *LightState `json:"lights,omitempty"` // the cabinet's light controller and what was last sent to it
}

type App struct {
	ctlOn atomic.Uint32 // which of knownControllers are plugged in now (controllers.go)
	kind  atomic.Int32  // 0 not asked yet, 1 a Polycade, 2 another PC (kind.go)
	dir   string
	cfg   Config
	cfgMu sync.RWMutex // guards the cfg fields that change while the app runs; see romRoots and the others
	mu    sync.RWMutex
	games []*Game
	byID  map[string]*Game
	unk   []string
	st    State
	stMu  sync.Mutex
	// Saving state.json: the file is written after stMu is let go, so a slow disk never holds up
	// what reads the state. stSeq numbers each save (under stMu); stSaveMu lets one write happen at a
	// time and stWritten (under stSaveMu) is the newest one on disk, so an older save never lands
	// over a newer one.
	stSaveMu  sync.Mutex
	stSeq     uint64
	stWritten uint64

	scanning   bool
	scanMsg    string
	setupMu    sync.Mutex
	setupMsg   string                // what first-run setup is doing, under setupMu
	findMsg    string                // what Find Missing Art is doing, under setupMu; "" when idle
	findStop   atomic.Bool           // the owner asked Find Missing Art to stop
	pickMu     sync.Mutex            // guards pick
	acMu       sync.Mutex            // guards acCache
	pickWG     sync.WaitGroup        // Choose Art requests being answered; the tests wait for them
	picks      []*pickSession        // the lists open Choose Art pages are working from, newest last
	acCache    *artcadeCache         // Artcade's listing, kept between looks at single games
	guideMu    sync.Mutex            // guards guideSlots and guideSess
	guideSlots map[string]*guideSlot // the manual packs' lists of files, read as they are needed
	guideSess  []*guideSession       // the lists open Guidebook pages are working from, newest last
	guideOnce  sync.Once             // clears what an earlier run fetched to look at
	guideSeq   atomic.Uint64         // names the files fetched to look at
	bleMu      sync.Mutex            // one thing uses the Bluetooth radio at a time; guards ble
	ble        bleLink               // the radio, made the first time Cabinet Lights needs it
	importing  map[string]bool       // emulators being copied from Polycade, or waiting their turn ("RetroArch", "MAME"), under setupMu
	jobsMu     sync.Mutex
	jobs       map[string]bool // names of background jobs running (see startExclusive)

	// What the last scan found in each system folder, so the next one can reuse
	// folders that did not change (see scan_cache.go). Guarded by mu.
	scanFolders map[string]*folderScan
	scanReused  int  // folders the last scan reused
	scanSame    bool // the last scan reused every folder and found no other: the library is what it was
	cacheOK     bool // library.gob on disk holds what scanFolders and games hold (under mu)

	subsMu sync.Mutex
	subs   map[chan string]bool

	sess        *Session
	tool        *exec.Cmd // RetroArch opened on its own menu from Settings
	marq        string    // id of the game the marquee display is showing, "" for none
	unlockUntil time.Time // the lock code was entered: settings stay open until then
	seMu        sync.Mutex
	pcMu        sync.Mutex

	fwHinted    atomic.Bool  // the Windows Firewall tip was shown
	steamWatch  atomic.Bool  // a reclaimFromSteam watch is running
	steamUntil  atomic.Int64 // when that watch ends, in Unix nanoseconds; each Exit press moves it on
	steamHinted atomic.Bool  // the "turn off Guide Button Focuses Steam" tip was shown

	upMu        sync.Mutex
	upAvail     *updateInfo // a newer version found by the last check
	upBusy      bool        // an update is being downloaded or installed
	updatedFrom string      // this start follows an update from that version
}

var app *App
var logFile *os.File
var logMu sync.Mutex
var logPath string
var logBytes int64

const maxLogBytes = 1 << 20

// openLog moves the log aside once it has grown past maxLogBytes and opens it
// for appending. The caller holds logMu, or is starting up.
func openLog(path string) {
	if logFile != nil {
		logFile.Close()
		logFile = nil
	}
	stuck := false
	if st, err := os.Stat(path); err == nil && st.Size() > maxLogBytes {
		stuck = os.Rename(path, path+".old") != nil // replaces the previous .old on Windows too
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	logFile, logBytes = f, 0
	if st, err := f.Stat(); err == nil && !stuck {
		logBytes = st.Size()
	}
	// stuck: the old log could not be moved aside (something has it open). Count from zero, so the
	// move is tried again after another megabyte and not on every line.
}

func logf(format string, a ...any) {
	logMu.Lock()
	defer logMu.Unlock()
	line := time.Now().Format("2006-01-02 15:04:05 ") + fmt.Sprintf(format, a...) + "\n"
	if logFile != nil {
		n, _ := logFile.WriteString(line)
		logBytes += int64(n)
		if logBytes > maxLogBytes && logPath != "" { // a cabinet left on for weeks must not fill its disk
			openLog(logPath)
		}
	} else {
		os.Stderr.WriteString(line)
	}
}

func main() {
	dev := flag.Bool("dev", false, "serve the UI on a fixed port without a window")
	dirFlag := flag.String("dir", "", "data directory (default: folder of the executable)")
	flag.Parse()
	if handOffToNewName() {
		return
	}

	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	if *dirFlag != "" {
		dir = *dirFlag
	}
	os.MkdirAll(filepath.Join(dir, "data"), 0o755)
	logPath = filepath.Join(dir, "data", "arcade.log")
	openLog(logPath)
	logf("---- arcade %s starting in %s", version, dir)

	app = &App{dir: dir, byID: map[string]*Game{}, subs: map[chan string]bool{}}
	app.loadConfig()
	app.loadState()
	app.loadCache()
	if !app.st.Setup && len(app.games) > 0 { // an install from before the setup screens existed
		app.st.Setup = true
		app.saveState()
	}

	token := "dev"
	addr := "127.0.0.1:8777"
	if !*dev {
		b := make([]byte, 12)
		rand.Read(b)
		token = hex.EncodeToString(b)
		addr = "127.0.0.1:0"
	}
	inst := filepath.Join(dir, "data", "instance.txt")
	if old, err := os.ReadFile(inst); err == nil && !*dev { // ask an already-running copy to step aside
		cl := http.Client{Timeout: 2 * time.Second}
		// only ever a copy of Jollycade on this PC: anything else in the file is left alone
		if u := instanceURL(string(old)); u != "" {
			if resp, err := cl.Post(u+"api/quit", "", nil); err == nil {
				resp.Body.Close()
				time.Sleep(1500 * time.Millisecond)
			}
		}
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		logf("listen: %v", err)
		os.Exit(1)
	}
	mux := http.NewServeMux()
	app.routes(mux, "/"+token)
	srv := &http.Server{Handler: localUI(ln.Addr().String(), mux), ReadHeaderTimeout: 10 * time.Second} // no WriteTimeout: /api/events stays open as long as the page does
	go srv.Serve(ln)
	url := fmt.Sprintf("http://%s/%s/", ln.Addr().String(), token)
	logf("ui at %s", url)
	os.WriteFile(inst, []byte(url), 0o644)

	if n, src := app.tune(); true {
		logf("menu tones: %s (%d notes), sounds on: %v", src, len(n), !app.st.Mute)
	}
	if f, src := app.saverFiles(); true {
		logf("screensaver: %s (%d files), after %d min", src, len(f), app.saverMinutes())
	}
	go app.setupEmulators()
	go func() {
		pc := app.refreshPC() // store games show up at once; the ROM folders take a few seconds longer
		app.rescanWith(pc, true)
	}()
	if app.st.UpdatedFrom != "" { // the first start after an update
		if app.st.UpdatedFrom != version {
			app.updatedFrom = app.st.UpdatedFrom
			logf("update: now %s, was %s", version, app.updatedFrom)
			app.pruneOldExes(1)
		}
		app.st.UpdatedFrom = ""
		app.saveState()
	}
	go app.updateWatcher()
	padNotice = func(msg string, ok bool) { app.emit("state", map[string]any{"ok": ok, "msg": msg}) }
	go padWatcher(app.onPad)
	go trackballWatcher(app.trackballOn, app.onPad)
	go app.controllerWatcher()
	migrateOldName()
	if app.st.IconVer != version { // a new build can carry a new icon: have Windows look again, once
		app.st.IconVer = version
		app.saveState()
		go refreshShellIcons()
	}
	go func() { // first run: fetch every screensaver and marquee set, quietly, once the menu is up
		time.Sleep(8 * time.Second)
		app.prefetchSets(false)
	}()
	if app.st.Setup {
		go ensureShortcut()
	}
	go func() { // a lookup cut short by closing, an update or a power cut carries on, once the menu is up
		time.Sleep(12 * time.Second)
		app.resumeFindArt()
	}()

	if *dev {
		fmt.Println(url)
		select {}
	}
	if !app.cfg.NoMarqueeDisplay && startMarquee(url+"marquee.html", filepath.Join(dir, "data", "webview-marquee")) {
		logf("marquee: second display found, marquee window opened on it")
	}
	runUI(url, filepath.Join(dir, "data", "webview"), app.cfg.Fullscreen)
	if s := app.session(); s != nil && !s.pc { // an emulator is closed with Jollycade; a store game is left running
		app.exitGame()
	}
	// a clean exit leaves no address behind for the next start to call, unless a newer copy
	// has already written its own there
	if b, err := os.ReadFile(inst); err == nil && strings.TrimSpace(string(b)) == url {
		os.Remove(inst)
	}
	logf("bye")
}

// ---------- config / state / cache ----------

func (a *App) p(parts ...string) string { return filepath.Join(append([]string{a.dir}, parts...)...) }

func (a *App) loadConfig() {
	a.cfg = Config{
		RomRoots:     defaultRoots(),
		RetroArchDir: a.p("emulators", "retroarch"),
		MameDir:      a.p("emulators", "mame"),
		OpenBORExe:   a.p("emulators", "openbor", "OpenBOR.exe"),
		ImportFrom:   defaultImportFrom(),
		Fullscreen:   true,
		CoreURL:      "https://buildbot.libretro.com/nightly/windows/x86_64/latest/",
		RetroArchURL: "https://buildbot.libretro.com/stable/1.22.2/windows/x86_64/RetroArch.7z",
	}
	path := a.p("config.json")
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &a.cfg); err != nil {
			logf("config.json is invalid (%v), using defaults", err)
			// Keep it: it may hold the owner's ROM folders and emulator paths,
			// and saveConfig below would otherwise overwrite it.
			if bad := path + ".bad-" + time.Now().Format("20060102-150405"); os.Rename(path, bad) == nil {
				logf("the unreadable config was kept as %s", bad)
			}
		}
	}
	a.saveConfig() // also adds settings introduced by newer versions
}

// Most of cfg is read once at start and never changes. These fields are set
// again while the app runs (first-run setup, Settings, emulator updates) and
// read at the same time by the scanner, launches and the UI, so they go
// through cfgMu: RomRoots, FolderMap, RetroArchDir, OpenBORExe and ArtFolder.

func (a *App) romRoots() []string {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return append([]string{}, a.cfg.RomRoots...) // never nil: the page reads it as a list, and nil goes out as null
}

func (a *App) setRomRoots(roots []string) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	a.cfg.RomRoots = roots
	a.saveConfigLocked()
}

// folderSystem is the system the owner assigned to a folder, "" for none.
func (a *App) folderSystem(dir string) string {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.cfg.FolderMap[strings.ToLower(dir)]
}

func (a *App) setFolderSystem(dir, sys string) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	if a.cfg.FolderMap == nil {
		a.cfg.FolderMap = map[string]string{}
	}
	a.cfg.FolderMap[strings.ToLower(dir)] = sys
	a.saveConfigLocked()
}

func (a *App) retroArchDir() string {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.cfg.RetroArchDir
}

func (a *App) setRetroArchDir(dir string) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	a.cfg.RetroArchDir = dir
	a.saveConfigLocked()
}

func (a *App) openBORExe() string {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.cfg.OpenBORExe
}

func (a *App) setOpenBORExe(exe string) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	a.cfg.OpenBORExe = exe
	a.saveConfigLocked()
}

func (a *App) loadState() {
	p := a.p("data", "state.json")
	if b, err := os.ReadFile(p); err == nil {
		if err := json.Unmarshal(b, &a.st); err != nil {
			logf("state.json is invalid (%v), starting with empty state", err)
			if bad := p + ".bad-" + time.Now().Format("20060102-150405"); os.Rename(p, bad) == nil {
				logf("the unreadable state was kept as %s", bad)
			}
		}
	}
	if !setDetail(a.st.Detail) {
		detailPref.Store(0)
	}
	go hardwareNow() // read once and logged, ahead of the first game that asks
	if a.st.Fav == nil {
		a.st.Fav = map[string]bool{}
	}
	if a.st.Plays == nil {
		a.st.Plays = map[string]*PlayStat{}
	}
}

// writeFileSync replaces path with b atomically, flushed to disk first. A
// cabinet is often switched off at the wall, and a half-written state.json or
// config.json loses every favourite, play count and setting.
func writeFileSync(path string, b []byte, perm os.FileMode) error {
	// a temporary file of its own for every call: two saves at once must not write into the same one
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, perm)
	}
	if err == nil {
		err = renameOver(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// renameOver is os.Rename that waits out Windows saying "Access is denied", which it does
// when the file being replaced is held for a moment by something else: another writer of
// the same file putting its own copy in place (seen on the Windows CI run of 3.3.1), or a
// virus scanner reading it. Up to about a quarter of a second, then the error stands.
func renameOver(tmp, path string) error {
	var err error
	for try := 0; try < 12; try++ {
		if err = os.Rename(tmp, path); err == nil || !os.IsPermission(err) {
			return err
		}
		time.Sleep(time.Duration(2+try*4) * time.Millisecond)
	}
	return err
}

// saveState writes the small user-state file atomically. Caller holds stMu, and still holds it
// when this returns. Where the save is the last thing done under the lock, saveStateUnlock is the
// one to use: it does not keep everything that reads the state waiting on the disk.
func (a *App) saveState() {
	if seq, b := a.encodeState(); b != nil {
		a.writeState(seq, b)
	}
}

// saveStateUnlock is saveState followed by stMu.Unlock(), with the file written after the lock is
// let go. It returns once this state, or a newer one, is on disk.
func (a *App) saveStateUnlock() {
	seq, b := a.encodeState()
	a.stMu.Unlock()
	if b != nil {
		a.writeState(seq, b)
	}
}

// encodeState takes the picture of the state that a save will write. Caller holds stMu.
func (a *App) encodeState() (uint64, []byte) {
	b, err := json.Marshal(a.st)
	if err != nil {
		logf("state: cannot encode: %v", err)
		return 0, nil
	}
	a.stSeq++
	return a.stSeq, b
}

func (a *App) writeState(seq uint64, b []byte) {
	a.stSaveMu.Lock()
	defer a.stSaveMu.Unlock()
	if seq <= a.stWritten { // a newer picture is on disk already, and it holds this change too
		return
	}
	if err := writeFileSync(a.p("data", "state.json"), b, 0o644); err != nil {
		logf("state: cannot save: %v", err)
		return
	}
	a.stWritten = seq
}

type cacheFile struct {
	Games   []*Game
	Extra   []gameExtra
	Unknown []string
	// Folder reuse (scan_cache.go). Only trusted when both versions match.
	Version int
	App     string
	Folders []folderScan
}
type gameExtra struct {
	Sort, Key, Image, Marquee, Video string
	Score                            int
	PrimSys, PrimAll                 bool
}

func (a *App) loadCache() {
	f, err := os.Open(a.p("data", "library.gob"))
	if err != nil {
		return
	}
	defer f.Close()
	var c cacheFile
	if gob.NewDecoder(f).Decode(&c) != nil || len(c.Extra) != len(c.Games) {
		return
	}
	for i, g := range c.Games {
		e := c.Extra[i]
		g.Sort, g.Key, g.Image, g.Marquee, g.Video, g.Score, g.PrimSys, g.PrimAll = e.Sort, e.Key, e.Image, e.Marquee, e.Video, e.Score, e.PrimSys, e.PrimAll
	}
	folders := map[string]*folderScan{}
	if c.Version == scanCacheVersion && c.App == version {
		byID := make(map[string]*Game, len(c.Games))
		for _, g := range c.Games {
			byID[g.ID] = g
		}
	next:
		for i := range c.Folders {
			fs := &c.Folders[i]
			for _, id := range fs.IDs {
				g := byID[id]
				if g == nil { // not in the saved library: scan the folder again
					continue next
				}
				fs.games = append(fs.games, g)
			}
			fs.IDs = nil
			folders[fs.Key] = fs
		}
	}
	a.mu.Lock()
	a.scanFolders, a.cacheOK = folders, true
	a.mu.Unlock()
	a.setGames(c.Games, c.Unknown)
	logf("cache: %d games", len(c.Games))
}

func (a *App) saveCache() {
	a.mu.RLock()
	c := cacheFile{Unknown: a.unk, Version: scanCacheVersion, App: version}
	saved := map[string]bool{}
	for _, g := range a.games {
		if isPC(g) { // store games are read fresh at every start
			continue
		}
		c.Games = append(c.Games, g)
		c.Extra = append(c.Extra, gameExtra{g.Sort, g.Key, g.Image, g.Marquee, g.Video, g.Score, g.PrimSys, g.PrimAll})
		saved[g.ID] = true
	}
next:
	for _, fs := range a.scanFolders {
		ids := make([]string, len(fs.games))
		for i, g := range fs.games {
			if !saved[g.ID] {
				continue next
			}
			ids[i] = g.ID
		}
		c.Folders = append(c.Folders, folderScan{Key: fs.Key, Sig: fs.Sig, Dirs: fs.Dirs, IDs: ids})
	}
	a.mu.RUnlock()
	tmp := a.p("data", "library.gob.tmp")
	f, err := os.Create(tmp)
	if err != nil {
		return
	}
	err = gob.NewEncoder(f).Encode(&c)
	if err == nil {
		err = f.Sync() // a lost cache is rebuilt by the next scan; a half-written one is not noticed
	}
	f.Close()
	if err == nil {
		err = os.Rename(tmp, a.p("data", "library.gob"))
	}
	a.mu.Lock()
	a.cacheOK = err == nil
	a.mu.Unlock()
}

func (a *App) setGames(games []*Game, unk []string) {
	m := make(map[string]*Game, len(games))
	for _, g := range games {
		m[g.ID] = g
		if g.low == "" { // only ever written here, before the game is shown; a game shown before has it already
			g.low = strings.ToLower(g.Title + " " + g.Tags)
			g.ctl = controllersFor(g)
		}
	}
	a.mu.Lock()
	a.games, a.byID, a.unk = games, m, unk
	a.mu.Unlock()
}

func (a *App) rescan() { a.rescanWith(nil, false) }

// rescanWith is rescan with the store games given when havePC is set: at start they have only just
// been read by refreshPC, and reading three stores twice in a row is wasted work.
func (a *App) rescanWith(pc []*Game, havePC bool) {
	a.mu.Lock()
	if a.scanning {
		a.mu.Unlock()
		return
	}
	a.scanning = true
	a.mu.Unlock()
	t0 := time.Now()
	games, unk := a.scanRoots(a.romRoots(), func(sys string, done, total int) {
		msg := fmt.Sprintf("Scanning %s (%d of %d)", sys, done+1, total)
		a.mu.Lock()
		a.scanMsg = msg
		a.mu.Unlock()
		a.emit("scan", map[string]any{"msg": msg})
	})
	a.pcMu.Lock()
	if !havePC {
		pc = a.scanPC()
	}
	a.mu.RLock()
	sameUnk := slices.Equal(a.unk, unk)
	a.mu.RUnlock()
	a.setGames(a.mergePC(games, pc), unk)
	a.pcMu.Unlock()
	a.mu.Lock()
	a.scanning, a.scanMsg = false, ""
	unchanged := a.scanSame && a.cacheOK && sameUnk
	a.mu.Unlock()
	logf("scan: %d games in %s (%d unknown folders)", len(games), time.Since(t0).Round(time.Millisecond), len(unk))
	if unchanged {
		logf("cache: nothing changed, library.gob left as it is")
	} else {
		a.saveCache()
	}
	a.emit("library", map[string]any{"count": len(games)})
}

// ---------- events ----------

// emit sends an event to every open /api/events stream. A stream whose buffer
// is full has fallen behind; rather than silently lose this event, it is closed,
// and the page reconnects and reloads what it shows.
func (a *App) emit(typ string, data any) {
	b, _ := json.Marshal(map[string]any{"type": typ, "data": data})
	a.subsMu.Lock()
	for ch := range a.subs {
		select {
		case ch <- string(b):
		default:
			logf("events: a listener fell behind; closing it so it reconnects")
			delete(a.subs, ch)
			close(ch)
		}
	}
	a.subsMu.Unlock()
}

// ---------- http ----------

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

// Check the exact address of this listener before even serving the UI or a redirect.
// The WebView sends an Origin on POST. Another copy asking us to quit has none.
func localUI(addr string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr {
			http.Error(w, "Wrong host", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); r.Method == http.MethodPost && origin != "" && origin != "http://"+addr {
			http.Error(w, "Wrong origin", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// New API actions require POST by default. Some reads share a route with a
// command, e.g. the marquee display reads what the menu sets with ?id=.
func postRequired(path string, r *http.Request) bool {
	switch path {
	case "/api/boot", "/api/games", "/api/game", "/api/health", "/api/events",
		"/api/browse", "/api/controllers", "/api/controls", "/api/collections",
		"/api/extras", "/api/hidden", "/api/random", "/api/pads", "/api/tune",
		"/api/saver", "/api/savers", "/api/marquees":
		return false
	case "/api/marquee":
		return r.URL.Query().Has("id")
	case "/api/hardware":
		return r.URL.Query().Has("send")
	case "/api/artpick":
		q := r.URL.Query()
		return q.Has("choose") || q.Has("online")
	case "/api/whatsnew":
		return r.URL.Query().Has("seen")
	case "/api/lights", "/api/findart", "/api/upcheck":
		return r.URL.RawQuery != ""
	}
	return strings.HasPrefix(path, "/api/")
}

func (a *App) routes(mux *http.ServeMux, pre string) {
	sub, _ := fs.Sub(uiFS, "ui")
	mux.Handle(pre+"/", http.StripPrefix(pre+"/", http.FileServer(http.FS(sub))))
	h := func(path string, f http.HandlerFunc) {
		if guarded[path] {
			inner := f
			f = func(w http.ResponseWriter, r *http.Request) {
				if a.locked() {
					writeJSON(w, map[string]any{"ok": false, "locked": true, "error": "Locked. Enter the code in Settings first."})
					return
				}
				inner(w, r)
			}
		}
		mux.HandleFunc(pre+path, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost && postRequired(path, r) {
				w.Header().Set("Allow", http.MethodPost)
				http.Error(w, "POST required", http.StatusMethodNotAllowed)
				return
			}
			f(w, r)
		})
	}

	a.setupRoutes(h)
	a.updateRoutes(h)
	a.whatsNewRoutes(h)
	a.extraRoutes(h)
	a.cabinetRoutes(h)
	a.v2Routes(h)
	h("/sysimg", a.hSysImg)
	h("/api/boot", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.boot()) })
	h("/api/games", a.hGames)
	h("/api/game", a.hGame)
	h("/api/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.health()) })
	h("/img", a.hImg)
	h("/api/events", a.hEvents)
	h("/api/fav", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		on := r.URL.Query().Get("on") == "1"
		a.stMu.Lock()
		if on {
			a.st.Fav[id] = true
		} else {
			delete(a.st.Fav, id)
		}
		a.saveStateUnlock()
		writeJSON(w, map[string]any{"ok": true})
	})
	h("/api/pref", func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		if v := r.URL.Query().Get("allVersions"); v != "" {
			a.st.AllVers = v == "1"
		}
		if v := r.URL.Query().Get("art"); v != "" {
			a.st.Art = v == "1"
		}
		if v := r.URL.Query().Get("tileFill"); v != "" {
			a.st.TileFill = v == "1"
		}
		switch v := r.URL.Query().Get("tileMotion"); v {
		case "off":
			a.st.TileMotion = ""
		case "one", "all":
			a.st.TileMotion = v
		}
		if v := r.URL.Query().Get("sysSort"); v == "name" || v == "games" {
			a.st.SysSort = v
		}
		if v := r.URL.Query().Get("sounds"); v != "" {
			a.st.Mute = v != "1"
		}
		if v := r.URL.Query().Get("marquee"); v != "" {
			a.st.NoMarq = v != "1"
			defer func() { a.showMarquee(a.marqNow()) }() // runs after stMu is let go: marq is under seMu, which launch holds while it takes stMu
		}
		if v := r.URL.Query().Get("marqueeFill"); v != "" {
			a.st.MarqBorder = v != "1"
			defer func() { a.showMarquee(a.marqNow()) }() // after stMu is let go, as above
		}
		if v := r.URL.Query().Get("trackball"); v != "" {
			a.st.Trackball = v == "1"
		}
		if v := r.URL.Query().Get("matchController"); v != "" {
			a.st.MatchCtl = v == "1"
		}
		if v := r.URL.Query().Get("cheevos"); v != "" {
			a.st.Cheevos = v == "1"
		}
		if v := r.URL.Query().Get("cheevosHard"); v != "" {
			a.st.CheevosHard = v == "1"
		}
		if v := r.URL.Query().Get("crt"); v == "off" || v == "light" || v == "heavy" {
			a.st.CRT = strings.TrimPrefix(v, "off")
		}
		if v := r.URL.Query().Get("detail"); setDetail(v) {
			a.st.Detail = strings.TrimPrefix(v, "auto")
		}
		if v := r.URL.Query().Get("attractSpeed"); v == "normal" || v == "slow" || v == "fast" {
			a.st.AttractSpeed = strings.TrimPrefix(v, "normal")
		}
		if v := r.URL.Query().Get("attract"); v != "" {
			a.st.Attract = v == "1"
		}
		if v := r.URL.Query().Get("saver"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 120 {
				a.st.Saver = n
				if n == 0 {
					a.st.Saver = -1
				}
			}
		}
		a.saveStateUnlock()
		writeJSON(w, map[string]any{"ok": true})
	})
	h("/api/launch", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		err := a.launch(q.Get("id"), q.Get("mode"))
		res := map[string]any{"ok": err == nil}
		if err != nil {
			res["error"] = err.Error()
			logf("launch %s: %v", q.Get("id"), err)
		}
		writeJSON(w, res)
	})
	h("/api/session", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		slot, _ := strconv.Atoi(q.Get("slot"))
		err := a.sessionCmd(q.Get("cmd"), slot)
		res := map[string]any{"ok": err == nil}
		if err != nil {
			res["error"] = err.Error()
		}
		writeJSON(w, res)
	})
	h("/api/findart", a.hFindArt)
	h("/api/findartkey", a.hFindArtKey)
	h("/api/artpick", a.hArtPick)
	h("/api/guide", a.hGuide)
	h("/guide", a.hGuideLook)
	h("/api/lights", a.hLights)
	h("/api/hardware", a.hHardware)
	h("/api/padpair", func(w http.ResponseWriter, r *http.Request) { // pair a Switch Pro Controller whose sync button is held
		writeJSON(w, map[string]any{"ok": true})
		go func() {
			if err := pairSwitchPad(40 * time.Second); err != nil {
				logf("pad pairing: %v", err)
				padNotice(err.Error(), false)
				return
			}
			padNotice("Switch Pro Controller connected.", true)
		}()
	})
	h("/api/rescan", func(w http.ResponseWriter, r *http.Request) { go a.rescan(); writeJSON(w, map[string]any{"ok": true}) })
	h("/api/update", func(w http.ResponseWriter, r *http.Request) {
		if !a.startExclusive("update", a.updateEverything) {
			writeJSON(w, map[string]any{"ok": false, "error": "An update is already running"})
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})
	h("/api/cores/install", func(w http.ResponseWriter, r *http.Request) {
		if !a.startExclusive("update", a.installMissingCores) { // the same name as Update Emulators: both write the core files
			writeJSON(w, map[string]any{"ok": false, "error": "An update is already running"})
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})
	h("/api/autostart", func(w http.ResponseWriter, r *http.Request) {
		err := setAutostart(r.URL.Query().Get("on") == "1")
		writeJSON(w, map[string]any{"ok": err == nil, "on": autostartOn()})
	})
	h("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true})
		go func() { time.Sleep(150 * time.Millisecond); quitUI() }()
	})
}

// startExclusive runs fn in the background unless a job with the same name is
// already running. Two updates at once would download into the same files and
// save config.json from two goroutines.
func (a *App) startExclusive(name string, fn func()) bool {
	a.jobsMu.Lock()
	defer a.jobsMu.Unlock()
	if a.jobs == nil {
		a.jobs = map[string]bool{}
	}
	if a.jobs[name] {
		return false
	}
	a.jobs[name] = true
	go func() {
		defer func() {
			a.jobsMu.Lock()
			delete(a.jobs, name)
			a.jobsMu.Unlock()
		}()
		fn()
	}()
	return true
}

func (a *App) setSetupMsg(m string) { a.setupMu.Lock(); a.setupMsg = m; a.setupMu.Unlock() }
func (a *App) getSetupMsg() string  { a.setupMu.Lock(); defer a.setupMu.Unlock(); return a.setupMsg }
func (a *App) setImporting(n string, on bool) {
	a.setupMu.Lock()
	if a.importing == nil {
		a.importing = map[string]bool{}
	}
	a.importing[n] = on
	a.setupMu.Unlock()
}
func (a *App) isImporting(n string) bool {
	a.setupMu.Lock()
	defer a.setupMu.Unlock()
	return a.importing[n]
}

func (a *App) boot() map[string]any {
	poly := a.polycade() // before any lock below: it takes the state's own
	hid := a.hiddenSnap()
	a.mu.RLock()
	defer a.mu.RUnlock()
	counts := map[string][2]int{}
	total, uniq, roms := 0, 0, 0
	for _, g := range a.games {
		if g.Hidden || hid.has(g) {
			continue
		}
		if !isPC(g) {
			roms++
		}
		c := counts[g.Sys]
		c[0]++
		if g.PrimSys {
			c[1]++
		}
		counts[g.Sys] = c
		total++
		if g.PrimAll {
			uniq++
		}
	}
	sys := []map[string]any{}
	for _, s := range systems {
		if c, ok := counts[s.ID]; ok {
			sys = append(sys, map[string]any{"id": s.ID, "name": s.Name, "files": c[0], "games": c[1], "kind": sysKind(&s), "img": a.sysImage(s.ID) != ""})
		}
	}
	a.stMu.Lock()
	st := map[string]any{"allVersions": a.st.AllVers, "favs": len(a.st.Fav), "art": a.st.Art, "setup": !a.st.Setup, "sounds": !a.st.Mute, "saver": a.saverMinutesLocked(), "sysSort": a.st.SysSort,
		"lock": a.st.Lock != "", "unlocked": a.st.Lock == "" || time.Now().Before(a.unlockUntil), "trackball": a.st.Trackball, "attractSpeed": a.st.AttractSpeed, "tileFill": a.st.TileFill, "tileMotion": a.st.TileMotion, "marqueeFill": !a.st.MarqBorder}
	marqOn, match := !a.st.NoMarq, a.st.MatchCtl
	var all [][2]string
	for _, s := range systems {
		if s.Emu != "pc" {
			all = append(all, [2]string{s.ID, s.Name})
		}
	}
	a.stMu.Unlock()
	a.seMu.Lock()
	var sess any
	if a.sess != nil {
		sess = a.sess.info()
	}
	a.seMu.Unlock()
	return map[string]any{"version": version, "polycade": poly, "systems": sys, "total": total, "roms": roms, "unique": uniq, "state": st, "scanning": a.scanning, "scanMsg": a.scanMsg, "setupMsg": a.getSetupMsg(), "session": sess, "autostart": autostartOn(), "romRoots": a.romRoots(), "artFolder": a.artFolder(), "allSystems": all, "match": a.matchState(match), "marqueeDisplay": hasMarqueeDisplay(), "marqueeOn": marqOn, "canInstall": a.canInstall(), "installDir": installDir, "dir": a.dir, "update": a.updateState(), "updatedFrom": a.updatedFrom}
}

// hGames returns a compact list: rows of [id, title, tags, sys, hasImage, beaten]. With count=1 it
// answers only how many there are, which is all the search box needs while a name is being typed:
// on a library of 60,000 the full list is four megabytes.
func (a *App) hGames(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sys, view, all, col := q.Get("sys"), q.Get("view"), q.Get("all") == "1", q.Get("col")
	var ctl ctlSet // with ctl=yoke,spinner: only the games one of these suits
	if v := q.Get("ctl"); v != "" {
		for _, id := range strings.Split(v, ",") {
			ctl |= ctlBit(id)
		}
	}
	hid, beaten := a.hiddenSnap(), a.beatenSnap()
	terms := strings.Fields(strings.ToLower(q.Get("q")))
	// only what this view reads is copied
	var fav map[string]bool
	var plays map[string]int64
	a.stMu.Lock()
	art := a.st.Art
	switch view {
	case "fav":
		fav = make(map[string]bool, len(a.st.Fav))
		for k := range a.st.Fav {
			fav[k] = true
		}
	case "recent":
		plays = make(map[string]int64, len(a.st.Plays))
		for k, v := range a.st.Plays {
			plays[k] = v.Last
		}
	}
	a.stMu.Unlock()

	countOnly, n := q.Get("count") == "1", 0
	a.mu.RLock()
	var list []*Game
	for _, g := range a.games {
		if sys != "" && g.Sys != sys {
			continue
		}
		if hid.has(g) || (col != "" && !a.inCollection(g, col, beaten)) || (ctl != 0 && g.ctl&ctl == 0) {
			continue
		}
		switch view {
		case "fav":
			if !fav[g.ID] {
				continue
			}
		case "recent":
			if plays[g.ID] == 0 {
				continue
			}
		default:
			if g.Hidden && !all {
				continue
			}
			if !all {
				if sys != "" && !g.PrimSys {
					continue
				}
				if sys == "" && !g.PrimAll {
					continue
				}
			}
		}
		if len(terms) > 0 {
			t := g.low // lower-cased once, when the library was set (setGames)
			if t == "" {
				t = strings.ToLower(g.Title + " " + g.Tags)
			}
			ok := true
			for _, x := range terms {
				if !strings.Contains(t, x) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
		}
		if n++; !countOnly {
			list = append(list, g)
		}
	}
	a.mu.RUnlock()
	if countOnly {
		if view == "recent" { // that list stops at 60
			n = min(n, 60)
		}
		writeJSON(w, map[string]any{"count": n})
		return
	}
	if view == "recent" {
		sort.SliceStable(list, func(i, j int) bool { return plays[list[i].ID] > plays[list[j].ID] })
		if len(list) > 60 {
			list = list[:60]
		}
	}
	// Written out by hand: encoding/json spends more time on reflection here than everything
	// above takes together. TestGamesListIsValidJSON holds it to what encoding/json would send.
	buf := make([]byte, 0, 32+len(list)*80)
	buf = append(buf, `{"rows":[`...)
	for i, g := range list {
		img := byte('0')
		if g.Image != "" {
			img = '1'
		} else if art && (thumbSys[g.Sys] != "" || g.Sys == "steam") { // artWanted, without a lock for every game
			img = '2'
		}
		done := byte('0')
		if beaten[g.ID] {
			done = '1'
		}
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, '[')
		buf = appendJSONString(buf, g.ID)
		buf = append(buf, ',')
		buf = appendJSONString(buf, g.Title)
		buf = append(buf, ',')
		buf = appendJSONString(buf, g.Tags)
		buf = append(buf, ',')
		buf = appendJSONString(buf, g.Sys)
		buf = append(buf, ',', img, ',', done, ',', tileKind(g), ']')
	}
	buf = append(buf, "]}\n"...)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(buf)
}

// appendJSONString adds s to b as a JSON string. Bytes that are not UTF-8 become U+FFFD, as
// encoding/json does.
func appendJSONString(b []byte, s string) []byte {
	const hex = "0123456789abcdef"
	b = append(b, '"')
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if c >= 0x20 && c != '"' && c != '\\' {
				i++
				continue
			}
			b = append(b, s[start:i]...)
			switch c {
			case '"', '\\':
				b = append(b, '\\', c)
			case '\n':
				b = append(b, '\\', 'n')
			case '\r':
				b = append(b, '\\', 'r')
			case '\t':
				b = append(b, '\\', 't')
			default:
				b = append(b, '\\', 'u', '0', '0', hex[c>>4], hex[c&0xf])
			}
			i++
			start = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b = append(b, s[start:i]...)
			b = append(b, `\ufffd`...)
			i += size
			start = i
			continue
		}
		i += size
	}
	b = append(b, s[start:]...)
	return append(b, '"')
}

func (a *App) hGame(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	a.mu.RLock()
	g := a.byID[id]
	vers := []map[string]any{}
	if g != nil {
		fam := systemByID[g.Sys].Family
		for _, o := range a.games {
			if o.Key == g.Key && systemByID[o.Sys].Family == fam && o.ID != g.ID {
				vers = append(vers, map[string]any{"id": o.ID, "title": o.Title, "tags": o.Tags, "sys": systemByID[o.Sys].Name})
			}
		}
	}
	a.mu.RUnlock()
	if g == nil {
		http.NotFound(w, r)
		return
	}
	s := systemByID[g.Sys]
	a.stMu.Lock()
	fav := a.st.Fav[id]
	var ps *PlayStat
	if p := a.st.Plays[id]; p != nil {
		copied := *p // the JSON encoder runs after the lock is released; countPlay may be changing the live one
		ps = &copied
	}
	beaten, hiddenByUser := a.st.Beaten[id], a.st.HideGame[id]
	a.stMu.Unlock()
	_, manual := a.manualFor(g)
	core, emuErr := a.emuFor(s)
	res := map[string]any{"game": g, "sysName": s.Name, "emu": s.Emu, "core": core, "fav": fav, "plays": ps, "versions": vers,
		"canArt": !isPC(g), "hasImage": g.Image != "" || a.artWanted(g), "hasMarquee": g.Marquee != "" && g.Marquee != g.Image, "hasVideo": g.Video != "", "states": a.listStates(g), "canStates": s.Emu == "retroarch" || canStatesAlone(s),
		"beaten": beaten, "hidden": hiddenByUser, "manual": manual, "canGuide": a.guideFile(g) != "", "guideSaved": fileIfExists(a.guideFile(g)) != "", "controls": len(a.controlsFor(g)["rows"].([]any)) > 0, "controllers": g.ctl.names()}
	var copying errCopying
	if errors.As(emuErr, &copying) {
		res["problem"], res["copying"] = emuErr.Error(), true
	} else if emuErr != nil {
		res["problem"] = emuErr.Error()
	} else if miss := a.missingBIOS(s); len(miss) > 0 && isStandalone(s) {
		res["needs"], res["needsSys"], res["needsName"] = a.setupNeeds(s), s.ID, s.Name
		res["problem"] = standalones[s.Emu].name + " needs " + miss[0]
	} else if len(miss) > 0 {
		res["needs"], res["needsSys"], res["needsName"] = a.setupNeeds(s), s.ID, s.Name
		res["problem"] = "Missing BIOS: " + strings.Join(miss, ", ")
	}
	writeJSON(w, res)
}

func (a *App) hImg(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a.mu.RLock()
	g := a.byID[q.Get("id")]
	a.mu.RUnlock()
	if g == nil {
		http.NotFound(w, r)
		return
	}
	p := g.Image
	motion, haveMotion := "", false
	switch q.Get("k") {
	case "marquee":
		p = g.Marquee
	case "motion":
		motion, haveMotion = a.marqueeMotion(g), true
		p = motion
	case "video":
		p = g.Video
	case "tile":
		p = g.Motion
	case "state":
		p = "" // the slot goes into a file name: only the ones Jollycade writes
		if slot := q.Get("slot"); validSlot(slot) {
			p = a.slotRead(g, slot) + ".png"
		}
	}
	if p == "" && q.Get("k") == "" && a.artWanted(g) {
		p = a.fetchArt(r.Context(), g) // given up when the page stops waiting: the tile was scrolled away
	}
	if p == "" {
		http.NotFound(w, r)
		return
	}
	if tw, _ := strconv.Atoi(q.Get("w")); tw > 0 && q.Get("k") == "" { // a tile: a small copy will do
		tw = thumbWidth(tw)
		thumbLive.Add(1) // warmThumbs waits while a tile on screen is being served
		p = a.thumb(p, tw, p == g.Motion)
		thumbLive.Add(-1)
		a.warmThumbs(tw)
	}
	if q.Get("k") != "state" {
		w.Header().Set("Cache-Control", "max-age=86400")
		if g.Picked != 0 || q.Get("k") == "tile" { // the owner's own choice, and moving art, can change at any time: ask each time, and get "not changed" back
			w.Header().Set("Cache-Control", "no-cache")
		}
	}
	if v := q.Get("v"); v != "" {
		if !haveMotion {
			motion = a.marqueeMotion(g)
		}
		if v != fileStamp(g.Marquee, motion) { // replaced since the address was made
			w.Header().Set("Cache-Control", "no-store")
		}
	}
	http.ServeFile(w, r, p)
}

func (a *App) hEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	ch := make(chan string, 64)
	a.subsMu.Lock()
	a.subs[ch] = true
	a.subsMu.Unlock()
	defer func() { a.subsMu.Lock(); delete(a.subs, ch); a.subsMu.Unlock() }()
	fmt.Fprint(w, "retry: 3000\n: hi\n\n") // the page waits 3s before reconnecting
	fl.Flush()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case m, ok := <-ch:
			if !ok { // emit dropped this listener
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", m)
			fl.Flush()
		case <-tick.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	os.MkdirAll(filepath.Dir(dst), 0o755)
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if e := out.Close(); err == nil {
		err = e
	}
	return err
}

// replaceFile copies src over dst without ever leaving dst half-written: the
// copy goes to a temporary file next to dst, is flushed to disk, and only then
// renamed over dst. If the copy fails or the power goes mid-way, the old dst
// is still there untouched.
func replaceFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	os.MkdirAll(filepath.Dir(dst), 0o755)
	out, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := out.Name()
	out.Chmod(0o644) // CreateTemp makes it owner-only; match what os.Create gives
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func defaultRoots() []string {
	if exists(`C:\ROMs`) {
		return []string{`C:\ROMs`}
	}
	return []string{}
}

// marqNow is the game the marquee display is showing.
func (a *App) marqNow() string {
	a.seMu.Lock()
	defer a.seMu.Unlock()
	return a.marq
}
