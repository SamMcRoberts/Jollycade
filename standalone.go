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
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	prepare func(home, dir string) error
	// alts are other names the program has gone by, tried in order when exe is not in the download.
	alts []string
	// layout makes the folders the owner is told to put things in, once the program is there.
	layout func(home, dir string)
}

var standalones = map[string]*standalone{
	"pcsx2": {id: "pcsx2", name: "PCSX2", exe: "pcsx2-qt.exe", install: installPCSX2, args: pcsx2Args, needs: pcsx2Needs, prepare: pcsx2Prepare, layout: pcsx2Layout},
	"rpcs3": {id: "rpcs3", name: "RPCS3", exe: "rpcs3.exe", install: installRPCS3, args: rpcs3Args, needs: rpcs3Needs, prepare: rpcs3Prepare},
	"eden":  {id: "eden", name: "Eden", exe: "eden-cli.exe", alts: []string{"yuzu-cmd.exe", "eden.exe"}, install: installEden, args: edenArgs, needs: edenNeeds, layout: edenLayout},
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

func (a *App) setStandaloneExe(e *standalone, exe string) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	if a.cfg.EmulatorExes == nil {
		a.cfg.EmulatorExes = map[string]string{}
	}
	a.cfg.EmulatorExes[e.id] = exe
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
				a.setStandaloneExe(e, exe)
				a.cfgMu.Lock()
				if a.cfg.EmulatorTags == nil {
					a.cfg.EmulatorTags = map[string]string{}
				}
				a.cfg.EmulatorTags[id] = tag
				a.cfgMu.Unlock()
				logf("update: %s %s installed at %s", e.name, tag, exe)
				if e.layout != nil {
					e.layout(dir, filepath.Dir(exe))
				}
				if e.prepare != nil && (e.needs == nil || len(e.needs(dir, filepath.Dir(exe))) == 0) { // now, not in front of the first game
					a.status("Setting up " + e.name + "…")
					if err := e.prepare(dir, filepath.Dir(exe)); err != nil {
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
			arc := a.p("data", "dl", as.Name)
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
// own questions off the cabinet's screen. A settings file that exists is left alone.
func pcsx2Prepare(home, dir string) error {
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
	if exists(ini) {
		return nil
	}
	return writeFileAtomic(ini, []byte("[UI]\nSettingsVersion = 1\nSetupWizardIncomplete = false\nConfirmShutdown = false\nStartFullscreen = true\nHideMouseCursor = true\n\n[AutoUpdater]\nCheckAtStartup = false\n\n[Folders]\nBios = "+bios+"\n\n"+pcsx2Pads()))
}

// pcsx2Pads is the controller part of PCSX2's settings: a DualShock 2 in port 1, played
// from any of the first four controllers Windows has (the cabinet's panels and whatever
// gamepad is plugged in), in the standard layout: the bottom face button is Cross. A
// settings file written with no bindings at all leaves PCSX2 deaf. Names are PCSX2
// 2.8's (Input/SDLInputSource.cpp, SIO/Pad/PadDualshock2.cpp).
func pcsx2Pads() string {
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
	b.WriteString("[InputSources]\nSDL = true\nXInput = false\n\n[Pad1]\nType = DualShock2\n")
	for _, kv := range binds {
		for pad := 0; pad < 4; pad++ { // a key given more than once is a list: any of them
			fmt.Fprintf(&b, "%s = SDL-%d/%s\n", kv[0], pad, kv[1])
		}
	}
	return b.String()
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
	return []string{"--no-gui", "--fullscreen", g.Path}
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
func rpcs3Prepare(home, dir string) error {
	if rpcs3Firmware(dir) {
		return nil
	}
	pup := rpcs3PUP(home)
	if pup == "" {
		return errors.New("the PS3 system software is not installed: put PS3UPDAT.PUP in " + home)
	}
	// --headless: with its window RPCS3 asks and reports in dialogs, and without --headless
	// it refuses to install when told --no-gui (rpcs3.cpp).
	cmd := exec.Command(filepath.Join(dir, "rpcs3.exe"), "--headless", "--installfw", pup)
	cmd.Dir = dir
	procAttr(cmd)
	logf("rpcs3: installing the PS3 system software from %s", pup)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	// It may not close by itself when it has finished: once the files are there and have
	// stopped arriving, it is closed.
	last, quiet := -1, 0
	tick := time.NewTicker(rpcs3Poll)
	defer tick.Stop()
	for end := time.Now().Add(10 * time.Minute); ; {
		select {
		case err := <-done:
			if !rpcs3Firmware(dir) {
				return fmt.Errorf("RPCS3 closed without installing the PS3 system software (%v)", err)
			}
			return nil
		case <-tick.C:
			ents, _ := os.ReadDir(filepath.Join(dir, "dev_flash", "sys", "external"))
			if len(ents) > 0 && len(ents) == last {
				quiet++
			} else {
				quiet = 0
			}
			last = len(ents)
			if quiet >= 10 {
				cmd.Process.Kill()
				<-done
				logf("rpcs3: system software in place (%d modules), RPCS3 closed", last)
				return nil
			}
			if time.Now().After(end) {
				cmd.Process.Kill()
				<-done
				return errors.New("RPCS3 did not finish installing the PS3 system software")
			}
		}
	}
}

var rpcs3Poll = time.Second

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
