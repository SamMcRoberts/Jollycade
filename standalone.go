package main

// Standalone emulators: PCSX2 (PlayStation 2), RPCS3 (PlayStation 3) and NxEmu (Nintendo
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
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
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
	// install downloads and unpacks the emulator into dir. It returns the release it took.
	install func(a *App, dir string) (string, error)
	// args are the arguments that start one game, full screen, and end with it.
	args func(dir string, g *Game) []string
	// needs names what the owner still has to supply, in words for the screen. Empty: ready.
	// home is the emulator's folder under emulators\, where the owner puts things; dir is
	// where its program is, which is the same folder unless the download wrapped it in one.
	needs func(home, dir string) []string
	// prepare runs before each start: settings the emulator must have to start unattended.
	prepare func(home, dir string) error
}

var standalones = map[string]*standalone{
	"pcsx2": {id: "pcsx2", name: "PCSX2", exe: "pcsx2-qt.exe", install: installPCSX2, args: pcsx2Args, needs: pcsx2Needs, prepare: pcsx2Prepare},
	"rpcs3": {id: "rpcs3", name: "RPCS3", exe: "rpcs3.exe", install: installRPCS3, args: rpcs3Args, needs: rpcs3Needs, prepare: rpcs3Prepare},
	"nxemu": {id: "nxemu", name: "NxEmu", exe: "nxemu.exe", install: installNxEmu, args: nxemuArgs},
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
	return e.needs(a.standaloneDir(e), filepath.Dir(a.standaloneExe(e)))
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
	for _, id := range []string{"pcsx2", "rpcs3", "nxemu"} {
		e := standalones[id]
		if exists(a.standaloneExe(e)) || !a.hasGamesFor(id) {
			continue
		}
		dir := a.standaloneDir(e)
		a.status("Downloading " + e.name + "…")
		tag, err := e.install(a, dir)
		if err == nil {
			if exe := findFile(dir, e.exe, ""); exe != "" {
				a.setStandaloneExe(e, exe)
				logf("update: %s %s installed at %s", e.name, tag, exe)
				continue
			}
			err = fmt.Errorf("%s was not in the download", e.exe)
		}
		logf("update: %s failed: %v", e.name, err)
		problems = append(problems, e.name+": "+err.Error())
	}
	return
}

// ghAsset downloads the newest release asset of a GitHub repository whose name pick
// accepts, and unpacks it into dir.
func (a *App) ghAsset(repo, dir string, pick func(name string) bool) (string, error) {
	rels, err := ghReleases(repo)
	if err != nil {
		return "", err
	}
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

func installPCSX2(a *App, dir string) (string, error) {
	// pcsx2-v2.8.2-windows-x64-Qt.7z, beside an installer and a symbols archive
	return a.ghAsset("PCSX2/pcsx2", dir, pcsx2Asset)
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
	return writeFileAtomic(ini, []byte("[UI]\nSettingsVersion = 1\nSetupWizardIncomplete = false\nConfirmShutdown = false\nStartFullscreen = true\nHideMouseCursor = true\n\n[AutoUpdater]\nCheckAtStartup = false\n\n[Folders]\nBios = "+bios+"\n"))
}

// ---------- RPCS3 ----------

func installRPCS3(a *App, dir string) (string, error) {
	// rpcs3-v0.0.44-20783-127867be_win64_msvc.7z, beside its .sha256
	return a.ghAsset("RPCS3/rpcs3-binaries-win", dir, rpcs3Asset)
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
	cmd := exec.Command(filepath.Join(dir, "rpcs3.exe"), "--installfw", pup)
	cmd.Dir = dir
	procAttr(cmd)
	logf("rpcs3: installing the PS3 system software from %s", pup)
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("RPCS3 could not install the PS3 system software: %v", err)
		}
	case <-time.After(10 * time.Minute):
		cmd.Process.Kill()
		return errors.New("RPCS3 did not finish installing the PS3 system software")
	}
	if !rpcs3Firmware(dir) {
		return errors.New("RPCS3 closed without installing the PS3 system software")
	}
	return nil
}

// ---------- NxEmu ----------

var (
	nxemuDownloads = "https://www.nxemu.com/downloads.html"
	// the release's Windows build: /download/nxemu-0-8-0-1152-0ea97fb8-zip. Development
	// builds are nxemu-dev-…, which the digit after "nxemu-" leaves out.
	reNxEmuZip = regexp.MustCompile(`href="((?:https://www\.nxemu\.com)?/download/nxemu-[0-9][0-9a-z-]*-zip)"`)
)

func installNxEmu(a *App, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", nxemuDownloads, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Jollycade/"+version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("nxemu.com answered HTTP %d", resp.StatusCode)
	}
	page, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	m := reNxEmuZip.FindSubmatch(page)
	if m == nil {
		return "", errors.New("no Windows release found on nxemu.com's download page")
	}
	u := string(m[1])
	if strings.HasPrefix(u, "/") {
		base := nxemuDownloads[:strings.Index(nxemuDownloads[8:], "/")+8]
		u = base + u
	}
	tag := strings.TrimSuffix(u[strings.LastIndex(u, "/")+1:], "-zip")
	arc := a.p("data", "dl", "nxemu.zip")
	if err := downloadFile(u, arc, nil); err != nil {
		return "", err
	}
	return tag, a.extract(arc, dir)
}

func nxemuArgs(dir string, g *Game) []string {
	// end with the game, say why on stderr when it will not load, ask nothing on the way out
	return []string{"--fullscreen", "--exit-on-stop", "--exit-on-error", "--no-confirm-stop", g.Path}
}
