package main

// Standalone emulators: PCSX2 (PlayStation 2), RPCS3 (PlayStation 3) and Eden (Nintendo
// Switch). RetroArch has no core for these that matches the emulator itself, so each runs
// as its own program, the way OpenBOR does: Jollycade starts it on one game, full screen,
// with its own window hidden, and Exit Game closes it.
//
// Each lives in its own folder under emulators\ and keeps its settings there, so nothing
// of it lands in the owner's Documents or AppData. Jollycade downloads the emulator from
// its project's own release page when asked (Update Emulators), and only when the
// library has games for it. It never downloads a BIOS, firmware, keys or a game: what an
// emulator needs from the owner's own console is named on the game's page and in
// Settings, with the folder to put it in.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// standalone describes one of these emulators.
type standalone struct {
	id   string // the System.Emu value, and the folder under emulators\
	name string
	exe  string // the program's file name
	// install downloads and unpacks the emulator's newest release into dir and returns its
	// name. When that is the release already there (have), it downloads nothing.
	install func(a *App, dir, have string) (string, error)
	// args are the arguments that start one game, full screen, and end with it.
	args func(dir string, g *Game) []string
	// needs names what the owner still has to supply, in words for the screen. Empty: ready.
	// home is the emulator's folder under emulators\, where the owner puts things; dir is
	// where its program is, which is the same folder unless the download wrapped it in one.
	needs func(home, dir string) []string
	// prepare runs before each start: settings the emulator must have to start unattended.
	// g is the game about to start, nil when setting up after an install.
	prepare func(home, dir string, g *Game) error
	// alts are other names the program has gone by, tried in order when exe is not in the download.
	alts []string
	// Save states, for emulators that can be told to save and load from outside. save has
	// the emulator write a state and returns that file (its scratch); load has it read that
	// same file back; thumb takes a picture out of a state; withState adds what starts a
	// game from a state file to the arguments.
	save      func(a *App, s *Session) (string, error)
	load      func(a *App, s *Session) error
	thumb     func(state, png string) error
	withState func(dir, state string, args []string) ([]string, error)
	// layout makes the folders the owner is told to put things in, once the program is there.
	layout func(home, dir string)
}

var standalones = map[string]*standalone{
	"pcsx2": {id: "pcsx2", name: "PCSX2", exe: "pcsx2-qt.exe", install: installPCSX2, args: pcsx2Args, needs: pcsx2Needs, prepare: pcsx2Prepare, layout: pcsx2Layout, save: pcsx2Save, load: pcsx2Load, thumb: pcsx2Thumb, withState: pcsx2WithState},
	"rpcs3": {id: "rpcs3", name: "RPCS3", exe: "rpcs3.exe", install: installRPCS3, args: rpcs3Args, needs: rpcs3Needs, prepare: rpcs3Prepare},
	"eden":  {id: "eden", name: "Eden", exe: "eden-cli.exe", alts: []string{"yuzu-cmd.exe", "eden.exe"}, install: installEden, args: edenArgs, needs: edenNeeds, prepare: edenPrepare, layout: edenLayout},
}

func isStandalone(s *System) bool { return s != nil && standalones[s.Emu] != nil }

func (a *App) standaloneDir(e *standalone) string { return a.p("emulators", e.id) }

// standaloneExe is the emulator's program: where the last install found it, else its usual
// place. Archives differ in whether they wrap everything in a folder, so the place is
// written down at install time instead of being searched for on every game page.
func (a *App) standaloneExe(e *standalone) string {
	a.cfgMu.RLock()
	p := a.cfg.EmulatorExes[e.id]
	a.cfgMu.RUnlock()
	if p != "" {
		return p
	}
	return filepath.Join(a.standaloneDir(e), e.exe)
}

func (a *App) setStandaloneExe(e *standalone, exe string) { a.setStandalone(e, exe, "") }

// setStandalone records where an emulator is and, when tag is given, which release it is,
// and saves both together: a tag set after the save was lost at the next start, and the
// emulator was then downloaded again by every Update Emulators.
func (a *App) setStandalone(e *standalone, exe, tag string) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	if a.cfg.EmulatorExes == nil {
		a.cfg.EmulatorExes = map[string]string{}
	}
	a.cfg.EmulatorExes[e.id] = exe
	if tag != "" {
		if a.cfg.EmulatorTags == nil {
			a.cfg.EmulatorTags = map[string]string{}
		}
		a.cfg.EmulatorTags[e.id] = tag
	}
	a.saveConfigLocked()
}

// standaloneNeeds is what the owner has to add before the system's games can start.
func (a *App) standaloneNeeds(s *System) []string {
	e := standalones[s.Emu]
	if e == nil || e.needs == nil || !exists(a.standaloneExe(e)) {
		return nil
	}
	home, exe := a.standaloneDir(e), a.standaloneExe(e)
	if e.layout != nil && exists(exe) {
		e.layout(home, filepath.Dir(exe))
	}
	return e.needs(home, filepath.Dir(exe))
}

// hasGames: the library has at least one game for an emulator of this kind.
func (a *App) hasGamesFor(emu string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, g := range a.games {
		if s := systemByID[g.Sys]; s != nil && s.Emu == emu {
			return true
		}
	}
	return false
}

// installStandalones downloads each standalone emulator the library has games for and
// that is not installed yet. Problems come back in the owner's words, one per emulator.
func (a *App) installStandalones() (problems []string) {
	for _, id := range []string{"pcsx2", "rpcs3", "eden"} {
		e := standalones[id]
		dir := a.standaloneDir(e)
		// wanted: there are games for it, or the owner has already made its folder (for a
		// BIOS, keys or system software) ahead of the games
		there := exists(a.standaloneExe(e))
		if !there && !(a.hasGamesFor(id) || exists(dir)) {
			continue
		}
		have := ""
		if there {
			a.cfgMu.RLock()
			have = a.cfg.EmulatorTags[id]
			a.cfgMu.RUnlock()
		}
		a.status("Checking " + e.name + "…")
		tag, err := e.install(a, dir, have)
		if err == nil && there && tag == have {
			continue // up to date
		}
		if err != nil && there { // the one installed still works
			logf("update: %s: could not look for a newer release: %v", e.name, err)
			continue
		}
		if err == nil {
			exe := ""
			for _, name := range append([]string{e.exe}, e.alts...) {
				if exe = findFile(dir, name, ""); exe != "" {
					break
				}
			}
			if exe != "" {
				a.setStandalone(e, exe, tag)
				logf("update: %s %s installed at %s", e.name, tag, exe)
				if e.layout != nil {
					e.layout(dir, filepath.Dir(exe))
				}
				if e.prepare != nil && (e.needs == nil || len(e.needs(dir, filepath.Dir(exe))) == 0) { // now, not in front of the first game
					a.status("Setting up " + e.name + "…")
					if err := e.prepare(dir, filepath.Dir(exe), nil); err != nil {
						logf("update: %s set up: %v", e.name, err)
						problems = append(problems, e.name+": "+err.Error())
					}
				}
				continue
			}
			err = fmt.Errorf("%s was not in the download", e.exe)
		}
		logf("update: %s failed: %v", e.name, err)
		problems = append(problems, e.name+": "+err.Error())
	}
	return
}

// relAsset downloads the newest asset among rels whose name pick accepts, and unpacks it
// into dir.
func (a *App) relAsset(rels []ghRelease, repo, dir string, pick func(name string) bool) (string, error) {
	var lastErr error
	for _, r := range rels {
		for _, as := range r.Assets {
			if !pick(strings.ToLower(as.Name)) {
				continue
			}
			arc, err := a.dlPath(as.Name)
			if err != nil {
				lastErr = err
				continue
			}
			if err := downloadFile(as.URL, arc, nil); err != nil {
				lastErr = err
				continue
			}
			if err := a.extract(arc, dir); err != nil {
				lastErr = err
				continue
			}
			return r.Tag, nil
		}
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", errors.New("no Windows download found on " + repo + "'s release page")
}

// ---------- PCSX2 ----------

func installPCSX2(a *App, dir, have string) (string, error) {
	// pcsx2-v2.8.2-windows-x64-Qt.7z, beside an installer and a symbols archive
	// the list of releases is all nightly builds: the one marked latest is the stable one
	r, err := ghLatest("PCSX2/pcsx2")
	if err != nil {
		return "", err
	}
	if r.Tag == have {
		return have, nil
	}
	return a.relAsset([]ghRelease{r}, "PCSX2/pcsx2", dir, pcsx2Asset)
}

func pcsx2Asset(n string) bool {
	return strings.HasPrefix(n, "pcsx2-") && strings.HasSuffix(n, "-windows-x64-qt.7z")
}

func pcsx2Args(dir string, g *Game) []string {
	// -batch: close when the game closes. -nogui: no PCSX2 window behind the game.
	return []string{"-batch", "-nogui", "-fullscreen", "-portable", "--", g.Path}
}

// pcsx2BIOS is a PS2 BIOS in the emulator's bios folder: any file of the right size
// (4 MB, larger for late consoles) that is not one of the dump's small companion files.
func pcsx2BIOS(home string) bool {
	ents, _ := os.ReadDir(filepath.Join(home, "bios"))
	for _, e := range ents {
		if info, err := e.Info(); err == nil && !e.IsDir() && info.Size() >= 4<<20 && info.Size() <= 16<<20 {
			switch strings.ToLower(filepath.Ext(e.Name())) {
			case ".nvm", ".mec", ".txt":
			default:
				return true
			}
		}
	}
	return false
}

func pcsx2Layout(home, dir string) { os.MkdirAll(filepath.Join(home, "bios"), 0o755) }

func pcsx2Needs(home, dir string) []string {
	if pcsx2BIOS(home) {
		return nil
	}
	return []string{"a PS2 BIOS from your own console, in " + filepath.Join(home, "bios")}
}

// pcsx2Prepare makes the folder portable (settings beside the program) and, when PCSX2
// has never run there, writes the few settings that keep its first-run wizard and its
// own questions off the cabinet's screen (see pcsx2Settings). The rest of a settings file
// that exists is kept.
func pcsx2Prepare(home, dir string, g *Game) error {
	bios := filepath.Join(home, "bios")
	os.MkdirAll(bios, 0o755)
	for _, marker := range []string{"portable.txt", "portable.ini"} { // the name changed between versions
		if p := filepath.Join(dir, marker); !exists(p) {
			if err := os.WriteFile(p, nil, 0o644); err != nil {
				return err
			}
		}
	}
	ini := filepath.Join(dir, "inis", "PCSX2.ini")
	old, _ := os.ReadFile(ini)
	if now := pcsx2Settings(string(old), bios); now != string(old) {
		return writeFileAtomic(ini, []byte(now))
	}
	return nil
}

// ---------- RPCS3 ----------

func installRPCS3(a *App, dir, have string) (string, error) {
	// rpcs3-v0.0.44-20783-127867be_win64_msvc.7z, beside its .sha256. The release list
	// does not come newest first (a cabinet was given a 2021 build from it): latest does.
	r, err := ghLatest("RPCS3/rpcs3-binaries-win")
	if err != nil {
		return "", err
	}
	if r.Tag == have {
		return have, nil
	}
	return a.relAsset([]ghRelease{r}, "RPCS3/rpcs3-binaries-win", dir, rpcs3Asset)
}

func rpcs3Asset(n string) bool {
	return strings.HasPrefix(n, "rpcs3-") && strings.Contains(n, "win64") && strings.HasSuffix(n, ".7z")
}

func rpcs3Args(dir string, g *Game) []string {
	path := g.Path
	if id := pkgTitleID(g.Path); id != "" { // a package is installed into RPCS3 first (rpcs3Prepare) and started from there
		path = rpcs3Installed(dir, id)
	}
	return []string{"--no-gui", "--fullscreen", path}
}

// pkgTitleID reads the game's ID out of a PS3 package (.pkg): the header holds a content
// ID such as UP0001-NPUB30000_00-0000000000000000 at byte 48, and the nine characters
// after the first dash name the folder RPCS3 installs it into. "" when p is not a package.
func pkgTitleID(p string) string {
	if !strings.EqualFold(filepath.Ext(p), ".pkg") {
		return ""
	}
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := make([]byte, 0x30+36)
	if _, err := io.ReadFull(f, h); err != nil || string(h[:4]) != "\x7fPKG" {
		return ""
	}
	id := string(h[0x30+7 : 0x30+16])
	for _, c := range id {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return ""
		}
	}
	return id
}

func rpcs3Installed(dir, id string) string {
	return filepath.Join(dir, "dev_hdd0", "game", id, "USRDIR", "EBOOT.BIN")
}

// rpcs3Firmware: Sony's PS3 system software has been installed into RPCS3.
func rpcs3Firmware(dir string) bool {
	ents, _ := os.ReadDir(filepath.Join(dir, "dev_flash", "sys", "external"))
	return len(ents) > 0
}

func rpcs3PUP(dir string) string { return fileIfExists(filepath.Join(dir, "PS3UPDAT.PUP")) }

func rpcs3Needs(home, dir string) []string {
	if rpcs3Firmware(dir) || rpcs3PUP(home) != "" {
		return nil
	}
	return []string{"the PS3 system software file PS3UPDAT.PUP, from playstation.com, in " + home}
}

// rpcs3Prepare installs the PS3 system software the first time, from the PS3UPDAT.PUP
// the owner put in RPCS3's folder. RPCS3 does the installing itself and shows its own
// progress window; Jollycade waits for it.
func rpcs3Prepare(home, dir string, g *Game) error {
	if !rpcs3Firmware(dir) {
		pup := rpcs3PUP(home)
		if pup == "" {
			return errors.New("the PS3 system software is not installed: put PS3UPDAT.PUP in " + home)
		}
		logf("rpcs3: installing the PS3 system software from %s", pup)
		ext := filepath.Join(dir, "dev_flash", "sys", "external")
		err := rpcs3Headless(dir, []string{"--installfw", pup}, func() int { ents, _ := os.ReadDir(ext); return len(ents) })
		if !rpcs3Firmware(dir) {
			return fmt.Errorf("RPCS3 did not install the PS3 system software (%v)", err)
		}
	}
	if g == nil {
		return nil
	}
	// Exclusive full screen keeps the Windows key, Jollycade's pause menu and every other
	// window from coming in front of the game (seen on a cabinet: the only way out was
	// Ctrl+Alt+Del). Borderless full screen looks the same and lets them through.
	cfgFile := filepath.Join(dir, "config", "config.yml")
	if b, err := os.ReadFile(cfgFile); err == nil {
		now := reRPCS3Exclusive.ReplaceAll(b, []byte("${1}Disable"))
		// With the shader interpreter RPCS3 builds thousands of interpreter variants before
		// every start of every game ("Precompiling shader interpreter variants", minutes on a
		// cabinet's graphics). Without it shaders are built as a game first uses them and kept.
		now = reRPCS3Shader.ReplaceAll(now, []byte("${1}Async Recompiler (multi-threaded)"))
		if !bytes.Equal(now, b) {
			if err := writeFileAtomic(cfgFile, now); err != nil {
				return err
			}
		}
	} else {
		os.MkdirAll(filepath.Dir(cfgFile), 0o755)
		if err := writeFileAtomic(cfgFile, []byte("Video:\n  Shader Mode: Async Recompiler (multi-threaded)\n  Exclusive Fullscreen Mode: Disable\n")); err != nil {
			return err
		}
	}
	pads := filepath.Join(dir, "config", "input_configs", "global", "Default.yml")
	os.MkdirAll(filepath.Dir(pads), 0o755)
	if err := writeFileAtomic(pads, []byte(rpcs3Pads(padSlots()))); err != nil {
		return err
	}
	if strings.EqualFold(filepath.Ext(g.Path), ".pkg") {
		id := pkgTitleID(g.Path)
		if id == "" {
			return errors.New("this is not a PS3 package RPCS3 can install")
		}
		if exists(rpcs3Installed(dir, id)) {
			return nil
		}
		logf("rpcs3: installing %s (%s) from its package", g.Title, id)
		game := filepath.Join(dir, "dev_hdd0", "game", id)
		err := rpcs3Headless(dir, []string{"--installpkg", g.Path}, func() int {
			n := 0
			filepath.WalkDir(game, func(string, os.DirEntry, error) error { n++; return nil })
			if !exists(rpcs3Installed(dir, id)) {
				return 0
			}
			return n
		})
		if !exists(rpcs3Installed(dir, id)) {
			return fmt.Errorf("RPCS3 did not install the package: it may be an update or add-on, not a game (%v)", err)
		}
	}
	return nil
}

// padSlots lists Windows' controller numbers (0 to 3) that are connected now.
func padSlots() (on []int) {
	padMu.Lock()
	defer padMu.Unlock()
	for i := range padSnap {
		if padSnap[i].On {
			on = append(on, i)
		}
	}
	return
}

// padOrder puts connected controllers in player order for an emulator that takes one
// controller per player: controllers 3 and 4 first, then 1 and 2. On a two-panel cabinet
// the panels are 1 and 2 and a gamepad plugged in is 3, so a gamepad is player 1 and
// panel 1 moves to player 2; with no gamepad the panels are players 1 and 2.
func padOrder(on []int) (order []int) {
	for _, want := range []int{2, 3, 0, 1} {
		for _, i := range on {
			if i == want {
				order = append(order, i)
			}
		}
	}
	return
}

// rpcs3Pads is RPCS3's controller file for the controllers connected now, in the standard
// layout. With none it is written for controller 1, so one plugged in later still plays.
// Names are RPCS3's own (Emu/Io/pad_config.h, Input/xinput_pad_handler.cpp).
func rpcs3Pads(on []int) string {
	order := padOrder(on)
	if len(order) == 0 {
		order = []int{0}
	}
	binds := [][2]string{
		{"Left Stick Left", "LS X-"}, {"Left Stick Down", "LS Y-"}, {"Left Stick Right", "LS X+"}, {"Left Stick Up", "LS Y+"},
		{"Right Stick Left", "RS X-"}, {"Right Stick Down", "RS Y-"}, {"Right Stick Right", "RS X+"}, {"Right Stick Up", "RS Y+"},
		{"Start", "Start"}, {"Select", "Back"}, {"PS Button", "Guide"},
		{"Square", "X"}, {"Cross", "A"}, {"Circle", "B"}, {"Triangle", "Y"},
		{"Left", "Left"}, {"Down", "Down"}, {"Right", "Right"}, {"Up", "Up"},
		{"R1", "RB"}, {"R2", "RT"}, {"R3", "RS"}, {"L1", "LB"}, {"L2", "LT"}, {"L3", "LS"},
	}
	var b strings.Builder
	for player, pad := range order {
		fmt.Fprintf(&b, "Player %d Input:\n  Handler: XInput\n  Device: \"XInput Pad #%d\"\n  Config:\n", player+1, pad+1)
		for _, kv := range binds {
			fmt.Fprintf(&b, "    %s: %s\n", kv[0], kv[1])
		}
		b.WriteString("  Buddy Device: \"Null\"\n")
	}
	return b.String()
}

// rpcs3Headless runs RPCS3 with no window for an install. With its window RPCS3 asks and
// reports in dialogs, and under --no-gui it refuses to install (rpcs3.cpp). It may not
// close by itself when it has finished: once files reports the same count, above zero,
// for ten looks in a row, it is closed.
func rpcs3Headless(dir string, args []string, files func() int) error {
	cmd := exec.Command(filepath.Join(dir, "rpcs3.exe"), append([]string{"--headless"}, args...)...)
	cmd.Dir = dir
	procAttr(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	last, quiet := -1, 0
	tick := time.NewTicker(rpcs3Poll)
	defer tick.Stop()
	for end := time.Now().Add(15 * time.Minute); ; {
		select {
		case err := <-done:
			return err
		case <-tick.C:
			n := files()
			if n > 0 && n == last {
				quiet++
			} else {
				quiet = 0
			}
			last = n
			if quiet >= 10 || time.Now().After(end) {
				cmd.Process.Kill()
				<-done
				if quiet < 10 {
					return errors.New("RPCS3 did not finish")
				}
				return nil
			}
		}
	}
}

var rpcs3Poll = time.Second

var reRPCS3Shader = regexp.MustCompile(`(?m)^(\s*Shader Mode:\s*)(Async Recompiler with Shader Interpreter|Shader Interpreter only)\s*$`)

var reRPCS3Exclusive = regexp.MustCompile(`(?m)^(\s*Exclusive Fullscreen Mode:\s*)(Automatic|Enable)\s*$`)

// ---------- Eden ----------

// Eden publishes on its own Forgejo server (its GitHub release page was taken down), and
// the files themselves come from stable.eden-emu.dev.
const edenReleases = "https://git.eden-emu.dev/api/v1/repos/eden-emu/eden/releases?limit=10"

func installEden(a *App, dir, have string) (string, error) {
	rels, err := releasesAt(edenReleases, "eden-emu/eden")
	if err != nil {
		return "", err
	}
	for _, r := range rels { // newest first: the first with a build for ordinary PCs
		for _, as := range r.Assets {
			if edenAsset(strings.ToLower(as.Name)) {
				if r.Tag == have {
					return have, nil
				}
				return a.relAsset([]ghRelease{r}, "git.eden-emu.dev", dir, edenAsset)
			}
		}
	}
	return a.relAsset(rels, "git.eden-emu.dev", dir, edenAsset)
}

// edenAsset: Eden-Windows-v0.2.1-amd64-msvc-standard.zip, the build for any Intel or AMD
// PC. Release candidates sit in the same list and are passed over.
func edenAsset(n string) bool {
	return strings.HasPrefix(n, "eden-windows-") && strings.HasSuffix(n, "-amd64-msvc-standard.zip") && !strings.Contains(n, "-rc")
}

// edenArgs: the same two options start a game full screen in Eden's command-line program
// (which closes with the game) and in its desktop program, the fallback.
func edenArgs(dir string, g *Game) []string {
	return []string{"-f", "-g", g.Path}
}

// Eden keeps everything in a "user" folder beside its program when one is there, and
// otherwise in the Windows account's own folders, so the folder is made for it.
func edenKeys(dir string) string { return filepath.Join(dir, "user", "keys") }

func edenLayout(home, dir string) { os.MkdirAll(edenKeys(dir), 0o755) }

func edenNeeds(home, dir string) []string {
	if info, err := os.Stat(filepath.Join(edenKeys(dir), "prod.keys")); err == nil && info.Size() > 0 {
		return nil
	}
	return []string{"the file prod.keys from your own Switch, in " + edenKeys(dir)}
}
