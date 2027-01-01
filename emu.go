package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------- emulator discovery ----------

func (a *App) raExe() string   { return filepath.Join(a.retroArchDir(), "retroarch.exe") }
func (a *App) mameExe() string { return filepath.Join(a.cfg.MameDir, "mame.exe") }
func (a *App) corePath(c string) string {
	return filepath.Join(a.retroArchDir(), "cores", c+"_libretro.dll")
}

// errCopying says an emulator is missing only because it is still being copied
// from Polycade's folder, which takes a few minutes on first start.
type errCopying struct{ name string }

func (e errCopying) Error() string {
	return e.name + " is still being copied from Polycade's folder and will be ready in a few minutes"
}

// emuFor returns the core (or emulator) that will run a system, or why it can't run.
func (a *App) emuFor(s *System) (string, error) {
	switch s.Emu {
	case "retroarch":
		if !exists(a.raExe()) && a.isImporting("RetroArch") {
			return "", errCopying{"RetroArch"}
		}
		if !exists(a.raExe()) {
			return "", errors.New("RetroArch is not installed in " + a.retroArchDir())
		}
		for _, c := range s.Cores {
			if exists(a.corePath(c)) {
				return c, nil
			}
		}
		return "", fmt.Errorf("No emulator core installed for %s (needs %s)", s.Name, s.Cores[0])
	case "mame":
		if !exists(a.mameExe()) && a.isImporting("MAME") {
			return "", errCopying{"MAME"}
		}
		if !exists(a.mameExe()) {
			return "", errors.New("MAME is not installed in " + a.cfg.MameDir)
		}
		return "MAME", nil
	case "pc":
		return "installed on this PC", nil
	case "openbor":
		if exe := a.openBORExe(); !exists(exe) {
			return "", errors.New("OpenBOR.exe is not installed (" + exe + ")")
		}
		return "OpenBOR", nil
	}
	if e := standalones[s.Emu]; e != nil {
		if !exists(a.standaloneExe(e)) {
			return "", errors.New(e.name + " is not installed. Settings, Emulators, Update Emulators downloads it")
		}
		return e.name, nil
	}
	return "", errors.New("no emulator configured")
}

// biosDirs: where a system's BIOS files are looked for, the one to put them in first.
func (a *App) biosDirs(s *System) []string {
	if s.Machine != "" {
		return a.mameRomDirs()
	}
	return []string{filepath.Join(a.retroArchDir(), "system")}
}

func (a *App) missingBIOS(s *System) []string {
	if isStandalone(s) { // not a file in RetroArch's system folder: what the emulator itself needs
		if n := a.standaloneNeeds(s); n != nil {
			return n
		}
		return []string{}
	}
	miss := []string{}
	dirs := a.biosDirs(s)
	for _, group := range s.BIOS {
		alts := strings.Split(group, "|")
		ok := false
		for _, f := range alts {
			for _, d := range dirs {
				ok = ok || exists(filepath.Join(d, filepath.FromSlash(f)))
			}
		}
		if !ok {
			miss = append(miss, alts[0])
		}
	}
	return miss
}

func (a *App) health() map[string]any {
	a.mu.RLock()
	counts := map[string]int{}
	for _, g := range a.games {
		counts[g.Sys]++
	}
	unk := append([]string{}, a.unk...)
	a.mu.RUnlock()
	rows := []map[string]any{} // never nil: the page walks it, and nil goes out as null
	var needCores []string
	ready, total := 0, 0
	for i := range systems {
		s := &systems[i]
		if counts[s.ID] == 0 {
			continue
		}
		total++
		core, err := a.emuFor(s)
		bios := a.missingBIOS(s)
		var copying errCopying
		if errors.As(err, &copying) {
			bios = []string{} // the BIOS folder arrives with the copy
		}
		row := map[string]any{"id": s.ID, "name": s.Name, "files": counts[s.ID], "core": core, "bios": bios, "needs": a.setupNeeds(s), "note": s.Note, "machine": s.Machine, "ok": err == nil && len(bios) == 0, "copying": copying.name != ""}
		if err != nil {
			row["problem"] = err.Error()
			if s.Emu == "retroarch" && exists(a.raExe()) {
				needCores = append(needCores, s.Cores[0])
			}
		} else if len(bios) == 0 {
			ready++
		}
		rows = append(rows, row)
	}
	return map[string]any{"systems": rows, "ready": ready, "total": total, "missingCores": uniq(needCores), "unknownFolders": unk,
		"pads": padsConnected(), "retroarchDir": a.retroArchDir(), "retroarch": exists(a.raExe()), "mame": exists(a.mameExe()), "systemDir": filepath.Join(a.retroArchDir(), "system"), "coreUrl": a.cfg.CoreURL}
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ---------- first-run setup: copy the emulators Polycade already has ----------

func (a *App) setupEmulators() {
	src := a.cfg.ImportFrom
	if src == "" {
		logf("setup: no folder to import emulators from (importEmulatorsFrom is empty)")
		return
	}
	jobs := []struct{ name, from, to, probe string }{
		{"RetroArch", filepath.Join(src, "retroarch"), a.retroArchDir(), "retroarch.exe"},
		{"MAME", filepath.Join(src, "mame"), a.cfg.MameDir, "mame.exe"},
	}
	skip := map[string]bool{"retroarch_debug.exe": true, "mame.sym": true, "logs": true, "recordings": true, "screenshots": true, ".ds_store": true, "retroarch.cfg-old": true}
	todo := jobs[:0:0]
	for _, j := range jobs {
		if exists(filepath.Join(j.to, j.probe)) {
			logf("setup: %s already in %s", j.name, j.to)
			continue
		}
		if !exists(filepath.Join(j.from, j.probe)) {
			logf("setup: no %s to copy: %s not found", j.name, filepath.Join(j.from, j.probe))
			continue
		}
		todo = append(todo, j)
		a.setImporting(j.name, true) // the second one waits its turn: it is on its way too, not missing
	}
	for _, j := range todo {
		logf("setup: copying %s from %s", j.name, j.from)
		msg := "Copying Polycade's " + j.name + "…"
		a.setSetupMsg(msg)
		a.emit("setup", map[string]any{"msg": msg})
		n := 0
		tmpProbe := filepath.Join(j.to, j.probe)
		err := filepath.Walk(j.from, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if skip[strings.ToLower(info.Name())] {
				if info.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			rel, _ := filepath.Rel(j.from, p)
			dst := filepath.Join(j.to, rel)
			if info.IsDir() {
				return os.MkdirAll(dst, 0o755)
			}
			if strings.EqualFold(rel, j.probe) {
				return nil // copied last, so a half-finished copy is retried next start
			}
			n++
			if n%200 == 0 {
				msg := fmt.Sprintf("Copying Polycade's %s (%d files)…", j.name, n)
				a.setSetupMsg(msg)
				a.emit("setup", map[string]any{"msg": msg})
			}
			return copyFile(p, dst)
		})
		if err == nil {
			err = copyFile(filepath.Join(j.from, j.probe), tmpProbe)
		}
		a.setImporting(j.name, false)
		if err != nil {
			logf("setup: %s copy failed: %v", j.name, err)
		} else {
			logf("setup: %s ready (%d files)", j.name, n)
		}
		a.emit("library", map[string]any{}) // its systems can play now: refresh what the screen shows
	}
	a.setSetupMsg("")
	a.emit("setup", map[string]any{"msg": ""})
}

// ---------- save states ----------

func stem(p string) string { b := filepath.Base(p); return strings.TrimSuffix(b, filepath.Ext(b)) }

func (a *App) stateDir(g *Game) string { return a.p("saves", "states", g.Sys) }

// Save slots are Jollycade's own files. RetroArch only ever writes its "current slot" file, whose name depends on
// the RetroArch version and on a slot number it restores by itself, so that file is treated as scratch:
// a save is RetroArch writing scratch and Jollycade copying it into "<rom>.<pathhash>.slotN.state"; a load is the reverse.
// The path hash keeps two ROMs with the same file name (say in different subfolders of one system) from sharing
// slots. The auto and scratch files keep RetroArch's own "<rom>.state..." names, which RetroArch picks itself.
func (a *App) statePath(g *Game, slot string) string {
	base := filepath.Join(a.stateDir(g), stem(g.Path))
	switch slot {
	case "auto":
		return base + ".state.auto"
	case "", "0":
		return base + ".state"
	}
	return base + "." + gameID(g.Path) + ".slot" + slot + ".state"
}

// slotRead is the file to read a numbered slot from: Jollycade's own, else one written by an older Jollycade
// ("<rom>.slotN.state" up to 1.6.0, "<rom>.stateN" up to 1.3.0). The older names carry no path hash, so a ROM
// that shares its file name with another still sees their old slots until it saves over them.
func (a *App) slotRead(g *Game, slot string) string {
	p := a.statePath(g, slot)
	if exists(p) || slot == "auto" || slot == "" || slot == "0" {
		return p
	}
	dir, st := a.stateDir(g), stem(g.Path)
	for _, old := range []string{st + ".slot" + slot + ".state", st + ".state" + slot} {
		if o := filepath.Join(dir, old); exists(o) {
			return o
		}
	}
	return p
}

func (a *App) listStates(g *Game) []map[string]any {
	out := []map[string]any{}
	s := systemByID[g.Sys]
	if s.Emu == "mame" {
		if st, err := os.Stat(a.mameAutoState(g)); err == nil {
			out = append(out, map[string]any{"slot": "auto", "time": st.ModTime().Unix()})
		}
		return out
	}
	for _, slot := range []string{"auto", "1", "2", "3", "4"} {
		p := a.slotRead(g, slot)
		if st, err := os.Stat(p); err == nil {
			thumb := false
			if ts, err := os.Stat(p + ".png"); err == nil { // a picture older than the save belongs to an earlier save
				thumb = ts.ModTime().After(st.ModTime().Add(-15 * time.Second))
			}
			out = append(out, map[string]any{"slot": slot, "time": st.ModTime().Unix(), "thumb": thumb})
		}
	}
	return out
}

type fstamp struct {
	mod  time.Time
	size int64
}

// scratchFiles lists RetroArch's own state files for a game (never Jollycade's slot files, never pictures).
func scratchFiles(dir, stem string) map[string]fstamp {
	m := map[string]fstamp{}
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, stem+".state") || strings.HasSuffix(n, ".png") {
			continue
		}
		if fi, err := e.Info(); err == nil {
			m[n] = fstamp{fi.ModTime(), fi.Size()}
		}
	}
	return m
}

// raSave asks RetroArch to save and returns the file it wrote, once that file has stopped changing.
func (a *App) raSave(g *Game) (string, error) {
	dir, st := a.stateDir(g), stem(g.Path)
	before := scratchFiles(dir, st)
	for try := 0; try < 2; try++ {
		ra("SAVE_STATE")
		deadline := time.Now().Add(2500 * time.Millisecond)
		for time.Now().Before(deadline) {
			time.Sleep(60 * time.Millisecond)
			for n, f := range scratchFiles(dir, st) {
				if old, ok := before[n]; ok && old == f {
					continue
				}
				p := filepath.Join(dir, n)
				last, same := f, 0
				for end := time.Now().Add(3 * time.Second); time.Now().Before(end) && same < 2; {
					time.Sleep(80 * time.Millisecond)
					fi, err := os.Stat(p)
					if err != nil {
						continue
					}
					cur := fstamp{fi.ModTime(), fi.Size()}
					if cur == last && cur.size > 0 {
						same++
					} else {
						last, same = cur, 0
					}
				}
				if same < 2 {
					return "", errors.New("the save file never finished writing")
				}
				return p, nil
			}
		}
	}
	return "", errors.New("the emulator did not write a save state (this system may not support them)")
}

// saveSlot / loadSlot run with the game in front.
func (a *App) saveSlot(s *Session, slot string) error {
	started := time.Now()
	scratch, err := a.raSave(s.g)
	if err != nil {
		return err
	}
	s.scratch = scratch
	dst := a.statePath(s.g, slot)
	// replaceFile, not copyFile: a failed copy or a power cut mid-save must not
	// destroy the save that was already in this slot.
	if err := replaceFile(scratch, dst); err != nil {
		return err
	}
	now := time.Now()
	os.Chtimes(dst, now, now)
	for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end); time.Sleep(80 * time.Millisecond) { // its screenshot lands a moment later
		if fi, err := os.Stat(scratch + ".png"); err == nil && fi.ModTime().After(started.Add(-time.Second)) && fi.Size() > 0 {
			time.Sleep(120 * time.Millisecond)
			if replaceFile(scratch+".png", dst+".png") == nil {
				os.Chtimes(dst+".png", now, now)
			}
			break
		}
	}
	return nil
}

func (a *App) loadSlot(s *Session, slot string) error {
	src := a.slotRead(s.g, slot)
	if !exists(src) {
		return errors.New("nothing is saved in that slot")
	}
	if s.scratch == "" { // find out which file RetroArch reads by having it write one
		p, err := a.raSave(s.g)
		if err != nil {
			return err
		}
		s.scratch = p
	}
	if src != s.scratch {
		if err := copyFile(src, s.scratch); err != nil {
			return err
		}
	}
	time.Sleep(80 * time.Millisecond)
	ra("LOAD_STATE")
	return nil
}

// ---------- sessions ----------

// session returns the running session, if any. The watchers that end a
// session clear a.sess under seMu, so read it through here (or under seMu).
func (a *App) session() *Session {
	a.seMu.Lock()
	defer a.seMu.Unlock()
	return a.sess
}

type Session struct {
	g          *Game
	sys        *System
	cmd        *exec.Cmd
	started    time.Time
	menu       bool
	menuShown  atomic.Bool // the pause menu is open
	pauseMu    sync.Mutex  // guards suspended and lowered: the pause menu opening, closing and Exit Game can meet
	suspended  bool
	lowered    []uintptr // the game's always-on-top windows, lowered while the pause menu is open
	scratch    string    // the state file RetroArch itself writes this session
	pc         bool      // a store game: no child process of ours, followed by its install folder
	pids       []int
	pidMu      sync.Mutex
	cancel     chan struct{}
	cancelOnce sync.Once
	busy       sync.Mutex
	done       chan struct{}
	logPath    string

	firewallUp atomic.Bool // Windows Firewall's prompt is open and being kept in front
}

func (s *Session) info() map[string]any {
	return map[string]any{"id": s.g.ID, "title": s.g.Title, "sys": s.sys.Name, "emu": s.sys.Emu, "menu": s.menuShown.Load(), "states": s.sys.Emu == "retroarch" || canStatesAlone(s.sys)}
}

// ownsForeground reports whether the window in front belongs to the game itself.
func (s *Session) ownsForeground() bool {
	pid := foregroundPID()
	if pid == 0 {
		return false
	}
	if s.cmd != nil && s.cmd.Process != nil && s.cmd.Process.Pid == pid {
		return true
	}
	for _, p := range s.livePIDs() {
		if p == pid {
			return true
		}
	}
	return false
}

func ra(cmd string) {
	c, err := net.Dial("udp", "127.0.0.1:55355")
	if err != nil {
		return
	}
	c.Write([]byte(cmd))
	c.Close()
}

func (a *App) launch(id, mode string) error {
	a.mu.RLock()
	g := a.byID[id]
	a.mu.RUnlock()
	if g == nil {
		return errors.New("game not found")
	}
	a.showMarquee(g.ID)
	a.seMu.Lock()
	defer a.seMu.Unlock()
	if a.sess != nil {
		return errors.New("a game is already running")
	}
	sys := systemByID[g.Sys]
	core, err := a.emuFor(sys)
	if err != nil {
		return err
	}
	if sys.Emu == "pc" {
		return a.launchPC(g, sys)
	}
	if !exists(g.Path) {
		return errors.New("file is missing: " + g.Path)
	}
	var exe, cwd string
	var args []string
	resume := mode != "fresh"
	switch sys.Emu {
	case "retroarch":
		sd := a.stateDir(g)
		sv := a.p("saves", "battery", g.Sys)
		os.MkdirAll(sd, 0o755)
		os.MkdirAll(sv, 0o755)
		if strings.HasPrefix(mode, "slot") { // load a manual slot: make it the resume point
			if err := copyFile(a.slotRead(g, mode[4:]), a.statePath(g, "auto")); err != nil {
				return errors.New("that save state is missing")
			}
		}
		autoLoad := resume && exists(a.statePath(g, "auto"))
		ov := a.p("data", "retroarch-override.cfg")
		var b bytes.Buffer
		kv := func(k, v string) { fmt.Fprintf(&b, "%s = \"%s\"\n", k, v) }
		kv("network_cmd_enable", "true")
		kv("network_cmd_port", "55355")
		kv("savestate_auto_save", "true")
		kv("savestate_auto_load", strconv.FormatBool(autoLoad))
		kv("savestate_directory", sd)
		kv("savefile_directory", sv)
		kv("savestate_thumbnail_enable", "true")
		kv("savestate_auto_index", "false")
		kv("sort_savestates_enable", "false")
		kv("sort_savefiles_enable", "false")
		kv("savestates_in_content_dir", "false")
		kv("savefiles_in_content_dir", "false")
		kv("state_slot", "0")
		kv("notification_show_save_state", "false")
		kv("quit_press_twice", "false")
		// The cabinet's Exit button can also send Escape: it must never quit the game.
		// Exit Game is in Jollycade's pause menu.
		kv("input_exit_emulator", "nul")
		kv("pause_nonactive", "true")
		kv("config_save_on_exit", "false")
		kv("video_fullscreen", "true")
		a.stMu.Lock()
		cheevos, hard, crt := a.st.Cheevos, a.st.CheevosHard, a.st.CRT
		a.stMu.Unlock()
		kv("cheevos_enable", strconv.FormatBool(cheevos))
		if cheevos {
			kv("cheevos_hardcore_mode_enable", strconv.FormatBool(hard))
		}
		shader := a.crtShader(crt)
		if err := os.WriteFile(ov, b.Bytes(), 0o644); err != nil {
			return err
		}
		cfgFlag, cfgFile := "--appendconfig", ov
		if a.hasCoreOverride(core, g) {
			// RetroArch before 1.15 drops --appendconfig when it loads an override file, and with it the
			// pause menu's commands, the save slots and resume. Hand it one complete settings file instead.
			full := a.p("data", "retroarch-run.cfg")
			if err := a.writeFullConfig(full, b.Bytes()); err != nil {
				logf("retroarch: %v, using the short settings file", err)
			} else {
				cfgFlag, cfgFile = "--config", full
			}
		}
		exe, cwd = a.raExe(), a.retroArchDir()
		args = []string{"-L", a.corePath(core), g.Path, cfgFlag, cfgFile, "-v"}
		if shader != "" {
			args = append(args, "--set-shader", shader) // two arguments: RetroArch 1.8.5 rejects the = form
		}
	case "mame":
		exe, cwd = a.mameExe(), a.cfg.MameDir
		if sys.Machine != "" {
			args = a.machineArgs(g, sys, resume)
			break
		}
		rom := stem(g.Path)
		args = []string{rom, "-rompath", filepath.Dir(g.Path), "-skip_gameinfo"}
		if d := a.mameBezelDir(g); d != "" {
			args = append(args, "-artpath", d+";artwork") // MAME's own artwork folder still counts
		}
		if resume {
			args = append(args, "-autosave", "-state", "")
		} else if !exists(filepath.Join(a.cfg.MameDir, "sta", rom, "1.sta")) {
			args = append(args, "-state", "")
		}
	case "openbor":
		exe = a.openBORExe()
		cwd = filepath.Dir(exe)
		args = []string{g.Path}
	default:
		e := standalones[sys.Emu]
		if e == nil {
			return errors.New("no emulator configured")
		}
		exe = a.standaloneExe(e)
		cwd = filepath.Dir(exe)
		if n := a.standaloneNeeds(sys); len(n) > 0 {
			return errors.New(e.name + " needs " + n[0])
		}
		if e.prepare != nil {
			if err := e.prepare(a.standaloneDir(e), cwd, g); err != nil {
				return err
			}
		}
		args = e.args(cwd, g)
		if e.withState != nil { // Resume, or a save slot picked on the game's page
			from := ""
			if strings.HasPrefix(mode, "slot") {
				if from = a.slotRead(g, mode[4:]); !exists(from) {
					return errors.New("that save state is missing")
				}
			} else if resume && exists(a.statePath(g, "auto")) {
				from = a.statePath(g, "auto")
			}
			if from != "" {
				var err error
				if args, err = e.withState(cwd, from, args); err != nil {
					return err
				}
			}
		}
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = cwd
	procAttr(cmd)
	logPath := a.p("data", "last-run.log")
	if lf, err := os.Create(logPath); err == nil {
		cmd.Stdout, cmd.Stderr = lf, lf
		defer lf.Close()
	}
	logf("launch: %s %q", exe, args)
	if err := cmd.Start(); err != nil {
		return err
	}
	s := &Session{g: g, sys: sys, cmd: cmd, started: time.Now(), done: make(chan struct{}), logPath: logPath}
	a.sess = s
	a.countPlay(id)
	a.emit("session", map[string]any{"state": "running", "session": s.info()})
	if sys.Emu == "retroarch" {
		a.watchFirewall(s)
	}
	go a.bringGameToFront(s)
	go func() {
		err := cmd.Wait()
		a.seMu.Lock()
		if a.sess == s {
			a.sess = nil
		}
		a.seMu.Unlock()
		close(s.done) // after the session is cleared: whoever waits on done can start the next game at once
		dur := time.Since(s.started)
		a.addPlaytime(g.ID, dur)
		logf("exit: %s after %s (%v)", g.Title, dur.Round(time.Second), err)
		ev := map[string]any{"state": "ended", "id": g.ID}
		if dur < 5*time.Second {
			ev["failed"] = true
			ev["log"] = tailFile(logPath, 600)
		}
		focusUI()
		a.emit("session", ev)
	}()
	return nil
}

// hasCoreOverride: RetroArch loads config\<core>\<core>.cfg, <rom folder>.cfg and <rom>.cfg by itself,
// on top of its settings.
func (a *App) hasCoreOverride(core string, g *Game) bool {
	folder := coreFolder[core]
	if folder == "" {
		return false
	}
	for _, n := range []string{folder, filepath.Base(filepath.Dir(g.Path)), stem(g.Path)} {
		if exists(filepath.Join(a.retroArchDir(), "config", folder, n+".cfg")) {
			return true
		}
	}
	return false
}

// writeFullConfig writes a copy of RetroArch's own settings with ours in place of the same keys.
func (a *App) writeFullConfig(dst string, ours []byte) error {
	base, err := os.ReadFile(filepath.Join(a.retroArchDir(), "retroarch.cfg"))
	if err != nil {
		return err
	}
	key := func(l string) string { k, _, _ := strings.Cut(l, "="); return strings.TrimSpace(k) }
	set := map[string]bool{}
	for _, l := range strings.Split(string(ours), "\n") {
		set[key(l)] = true
	}
	const optsKey = "core_options_path"
	hasOpts := false
	var out bytes.Buffer
	for _, l := range strings.Split(strings.ReplaceAll(string(base), "\r\n", "\n"), "\n") {
		k := key(l)
		if k == "" || set[k] {
			continue
		}
		if k == optsKey {
			_, v, _ := strings.Cut(l, "=")
			if strings.Trim(strings.TrimSpace(v), `"`) == "" {
				continue
			}
			hasOpts = true
		}
		out.WriteString(l + "\n")
	}
	if !hasOpts { // left empty, RetroArch looks for the core options next to the settings file it was given
		fmt.Fprintf(&out, "%s = \"%s\"\n", optsKey, filepath.Join(a.retroArchDir(), "retroarch-core-options.cfg"))
	}
	out.Write(ours)
	return os.WriteFile(dst, out.Bytes(), 0o644)
}

func tailFile(p string, n int) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	if len(b) > n {
		b = b[len(b)-n:]
	}
	return string(b)
}

// onPad is called by the controller watcher: "menu" = guide button, or Back+Start held.
func (a *App) onPad(ev string) {
	a.seMu.Lock()
	s := a.sess
	a.seMu.Unlock()
	// Stick and buttons drive Jollycade whenever its window is in front: the menus, the pause
	// menu, and the screen behind a running game. While the game is in front they are its own.
	// While the pause menu is open they are the menu's even if another program (Steam, say)
	// took the front, but not while the game itself or Windows Firewall's prompt is in front.
	if strings.HasPrefix(ev, "nav:") {
		open := s != nil && s.menuShown.Load()
		if uiIsForeground() || (open && !s.firewallUp.Load() && !s.ownsForeground()) {
			a.emit("pad", map[string]any{"a": ev[4:]})
		}
		return
	}
	if ev != "menu" {
		return
	}
	if s == nil {
		a.seMu.Lock()
		tool := a.tool
		a.seMu.Unlock()
		if tool != nil { // Exit while RetroArch's menu is open: close it, keeping what was changed
			ra("QUIT")
			return
		}
		focusUI() // Exit button with no game running: bring Jollycade back to the front
		a.reclaimFromSteam(nil)
		a.emit("pad", map[string]any{"a": "exit"})
		return
	}
	if s.menuShown.Load() {
		a.sessionCmd("resume", 0)
		a.reclaimFromSteam(s)
	} else {
		a.openMenu(s)
		a.reclaimFromSteam(s)
	}
}

// bringGameToFront sees a starting emulator to the front. Windows gives the front to a
// program that was just started, but not reliably: when its window is slow to open (the first
// start after a boot, say), Jollycade can keep the front. The game then runs unseen behind it,
// and RetroArch, which pauses when it is not in front, does not run at all. Store games are
// left alone: their launchers open windows of their own.
func (a *App) bringGameToFront(s *Session) {
	pid := s.cmd.Process.Pid
	w := startWatch{
		done: s.done,
		// the pause menu owns the front while it is open, and watchFirewall brings the game back itself
		yield:  func() bool { return s.menuShown.Load() || s.firewallUp.Load() },
		front:  foregroundPID,
		opened: func() bool { return hasWindow(pid) },
		raise:  func() bool { return focusProcess(pid) },
		game:   pid,
		self:   os.Getpid(),
		tick:   200 * time.Millisecond,
		limit:  60 * time.Second,
	}
	switch raised, ok := w.run(); {
	case ok && raised > 0:
		logf("start: %s opened behind Jollycade; brought to the front", s.g.Title)
	case raised > 0:
		logf("start: %s opened behind Jollycade and could not be brought to the front; %q is in front", s.g.Title, foregroundExe())
	}
}

// startWatch is bringGameToFront's watch over who is in front, apart from Windows so it can be tested.
type startWatch struct {
	done       <-chan struct{} // the game ended
	yield      func() bool     // something else looks after the front from here on
	front      func() int      // the process in front, or 0
	opened     func() bool     // the game has a window
	raise      func() bool     // ask for the front for the game
	game, self int             // process ids
	tick       time.Duration
	limit      time.Duration // how long a game may take to open its window and settle
}

// run watches until the game has held the front for two seconds' worth of ticks: an emulator can
// open one window and swap it for another as it goes full screen. It raises the game only over
// Jollycade itself, or when nothing is in front, never over another program the player may have
// opened. raised is how often it had to; ok is whether the game settled in front.
func (w startWatch) run() (raised int, ok bool) {
	const settled, patience, most = 10, 3, 10
	held, behind := 0, 0
	for end := time.Now().Add(w.limit); time.Now().Before(end); {
		select {
		case <-w.done:
			return raised, false
		case <-time.After(w.tick):
		}
		if w.yield() {
			return raised, false
		}
		pid := w.front()
		if pid == w.game {
			behind = 0
			if held++; held >= settled {
				return raised, true
			}
			continue
		}
		held = 0
		if (pid != w.self && pid != 0) || !w.opened() {
			behind = 0
			continue
		}
		// a window that has just opened usually comes forward by itself: give it a moment
		if behind++; behind < patience {
			continue
		}
		if raised >= most {
			return raised, false
		}
		behind = 0
		if !w.yield() && w.raise() {
			raised++
		}
	}
	return raised, false
}

// watchFirewall looks after Windows Defender Firewall's prompt. Windows asks once
// for every new copy of RetroArch, because RetroArch listens for Jollycade's
// commands on all network interfaces. The prompt opens behind the full-screen
// game, so the screen looks frozen while the game waits. For the first 30
// seconds of a session, and for as long as a prompt is open, Jollycade raises
// the prompt; once it is answered, the game or the pause menu comes back to the
// front. Either answer works: Jollycade only talks to RetroArch on this PC.
func (a *App) watchFirewall(s *Session) {
	go func() {
		open := false
		before := visibleWindows()   // open before the game: never taken for its prompt
		seen := map[uintptr]string{} // windows that appear during the watch are logged, in case a prompt goes unrecognised
		for h, d := range before {
			seen[h] = d
		}
		for end := time.Now().Add(30 * time.Second); open || time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
			select {
			case <-s.done:
				return
			default:
			}
			for h, d := range visibleWindows() {
				if _, ok := seen[h]; !ok && len(seen) < 200 {
					seen[h] = d
					logf("window: %s appeared during the game", d)
				}
			}
			if h := firewallAlert(before); h != 0 {
				if !open {
					open = true
					s.firewallUp.Store(true)
					// Older RetroArch (Polycade's 1.8.5) puts its full-screen picture straight on
					// the display, over every window, so the raised prompt stays out of sight. A
					// window can be covered: leave full screen until the prompt is answered.
					// Jollycade always starts RetroArch full screen, so the toggle turns it off.
					ra("FULLSCREEN_TOGGLE")
					logf("firewall: Windows is asking whether RetroArch may use the network; leaving full screen and bringing the prompt to the front")
					if a.fwHinted.CompareAndSwap(false, true) {
						a.emit("state", map[string]any{"ok": true, "msg": "Windows Firewall asked about RetroArch. Jollycade only talks to RetroArch on this PC, so either answer is fine. Windows asks once for each new copy of RetroArch."})
					}
				}
				raiseWindow(h)
				continue
			}
			if open {
				open = false
				s.firewallUp.Store(false)
				ra("FULLSCREEN_TOGGLE")
				logf("firewall: prompt answered; back to full screen and the game")
				if s.menuShown.Load() {
					focusUI()
				} else {
					a.refocusGame(s)
				}
			}
		}
	}()
}

// Once Steam has run, it treats the controller's Guide button as its own and
// jumps to the front, and on a cabinet that is the same press as Exit: the
// pause menu opens behind Steam, or the game the player went back to is hidden
// behind it. Unless a Steam game is what is being played, take the front back
// for a few seconds after every Exit press, for the pause menu while it is open
// and otherwise for the game (or for Jollycade when no game runs). Asking
// Windows for the front is not enough, as Steam takes it straight back, so
// Steam's window is minimized. Turning off "Guide Button Focuses Steam" in
// Steam's controller settings stops it at the source, and the player is told
// so once. s is nil when no game is running.
func (a *App) reclaimFromSteam(s *Session) {
	if s != nil && s.g.Sys == "steam" {
		return
	}
	a.steamUntil.Store(time.Now().Add(4 * time.Second).UnixNano()) // a watch already running carries on for the latest press
	if !a.steamWatch.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.steamWatch.Store(false)
		took := 0
		for time.Now().UnixNano() < a.steamUntil.Load() {
			if a.session() != s { // a game started or ended: nothing to protect any more
				break
			}
			exe := foregroundExe()
			if exe != "steam.exe" && exe != "steamwebhelper.exe" {
				time.Sleep(100 * time.Millisecond)
				continue
			}
			if !minimizeForeground("steam.exe", "steamwebhelper.exe") { // something else is in front by now: leave it alone
				time.Sleep(100 * time.Millisecond) // and wait like every other turn: without this the loop ran a processor core flat out
				continue
			}
			took++
			if s != nil && !s.menuShown.Load() && s.cmd != nil && s.cmd.Process != nil {
				if took == 1 {
					logf("pad: Steam (%s) took the front after Exit; minimizing it and bringing the game back", exe)
				}
				focusProcess(s.cmd.Process.Pid)
			} else {
				if took == 1 {
					logf("pad: Steam (%s) took the front after Exit; minimizing it and bringing Jollycade back", exe)
				}
				focusUI()
			}
			time.Sleep(100 * time.Millisecond)
		}
		if took > 0 && a.steamHinted.CompareAndSwap(false, true) {
			a.emit("state", map[string]any{"ok": false, "msg": "Steam grabbed the Exit button. In Steam, open Settings > Controller and turn off \"Guide Button Focuses Steam\" to stop this."})
		}
	}()
}

// refocusGame brings RetroArch back to the front after it has gone back to full
// screen. Older RetroArch swaps in a new window when it changes mode: the old
// one can still be in front for a moment, and when it closes Windows hands the
// front to Jollycade. So keep at it until RetroArch has held the front for a
// full second, for up to six seconds.
func (a *App) refocusGame(s *Session) {
	held := 0
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		select {
		case <-s.done:
			return
		default:
		}
		if s.menuShown.Load() { // the pause menu opened meanwhile: it owns the front
			return
		}
		if foregroundExe() == "retroarch.exe" {
			if held++; held >= 5 {
				return
			}
			continue
		}
		held = 0
		focusProcess(s.cmd.Process.Pid)
	}
	logf("firewall: RetroArch did not take the front back; %q is in front", foregroundExe())
}

// The Exit button reaches here from the controller watcher and the page's own keys from a request,
// so two can arrive together: only the one that finds the menu shut opens it.
func (a *App) openMenu(s *Session) {
	if !s.menuShown.CompareAndSwap(false, true) {
		return
	}
	if s.sys.Emu != "retroarch" && !s.pc { // store games are left running: freezing them can upset online play
		// Take the screen before freezing the game. A frozen window cannot be lowered or give up
		// focus: MAME's always-on-top window would cover the menu, and focusUI would wait on it for good.
		// Held through the wait: an Exit Game that arrives meanwhile then finds the game frozen
		// and thaws it, where it used to look first and leave a closing emulator frozen.
		pid := s.cmd.Process.Pid
		s.pauseMu.Lock()
		s.lowered = lowerWindows(pid)
		focusUI()
		time.Sleep(200 * time.Millisecond) // let the game handle losing focus
		suspendProcess(pid)
		s.suspended = true
		s.pauseMu.Unlock()
	} else {
		focusUI()
	}
	go a.keepMenuInFront(s)
	a.emit("menu", map[string]any{"open": true, "session": s.info(), "states": a.listStates(s.g)})
}

// keepMenuInFront checks that the pause menu really reached the front, and tries
// again if not: another program (Steam, say) can take the front from it within
// moments. The log says which program held it.
func (a *App) keepMenuInFront(s *Session) {
	for try := 1; ; try++ {
		time.Sleep(300 * time.Millisecond)
		if !s.menuShown.Load() || uiIsForeground() {
			return
		}
		if s.firewallUp.Load() { // the firewall prompt is kept in front; the menu comes back once it is answered
			return
		}
		exe := foregroundExe()
		if s.sys.Emu != "retroarch" && !s.pc && s.ownsForeground() {
			// A frozen game's window cannot give up the front, and focusUI would wait on it for good.
			logf("menu: Jollycade is not in front (the frozen game %q is)", exe)
			return
		}
		if try > 3 {
			logf("menu: Jollycade could not take the front; %q kept it", exe)
			return
		}
		logf("menu: Jollycade is not in front (%q is); trying again", exe)
		focusUI()
	}
}

func (a *App) closeMenu(s *Session) {
	s.pauseMu.Lock()
	if s.suspended {
		resumeProcess(s.cmd.Process.Pid)
		s.suspended = false
		raiseWindows(s.lowered)
		s.lowered = nil
	}
	s.pauseMu.Unlock()
	s.menuShown.Store(false)
	a.emit("menu", map[string]any{"open": false})
	if s.pc {
		for _, p := range s.livePIDs() {
			if focusProcess(p) {
				break
			}
		}
		return
	}
	focusProcess(s.cmd.Process.Pid)
}

func (a *App) sessionCmd(cmd string, slot int) error {
	a.seMu.Lock()
	s := a.sess
	a.seMu.Unlock()
	if s == nil {
		return errors.New("no game is running")
	}
	switch cmd {
	case "resume":
		a.closeMenu(s)
	case "menu":
		a.openMenu(s)
	case "save", "load", "reset":
		alone := standalones[s.sys.Emu]
		if s.sys.Emu != "retroarch" && (alone == nil || alone.save == nil || cmd == "reset") {
			return errors.New("not available for this emulator")
		}
		if cmd != "reset" && (slot < 1 || slot > 4) {
			return errors.New("pick a slot from 1 to 4")
		}
		if cmd == "load" && !exists(a.slotRead(s.g, strconv.Itoa(slot))) {
			return errors.New("nothing is saved in that slot")
		}
		a.closeMenu(s)
		go func() {
			s.busy.Lock()
			defer s.busy.Unlock()
			time.Sleep(450 * time.Millisecond)
			n := strconv.Itoa(slot)
			var err error
			msg := ""
			switch cmd {
			case "save":
				if alone != nil {
					err = a.saveAlone(alone, s, n)
				} else {
					err = a.saveSlot(s, n)
				}
				msg = "Saved to slot " + n
			case "load":
				if alone != nil {
					err = a.loadAlone(alone, s, n)
				} else {
					err = a.loadSlot(s, n)
				}
				msg = "Loaded slot " + n
			case "reset":
				ra("RESET")
				return
			}
			if err != nil {
				msg = "Could not " + cmd + ": " + err.Error()
				logf("%s slot %s of %s failed: %v", cmd, n, s.g.Title, err)
			} else {
				logf("%s slot %s of %s (emulator file %s)", cmd, n, s.g.Title, filepath.Base(s.scratch))
			}
			time.Sleep(250 * time.Millisecond)
			ra("SHOW_MSG " + msg)
			a.emit("state", map[string]any{"cmd": cmd, "slot": n, "ok": err == nil, "msg": msg})
		}()
	case "exit":
		go a.exitGame()
	default:
		return errors.New("unknown command")
	}
	return nil
}

// exitGame closes the running emulator cleanly (so it writes its resume state), then forcibly if it must.
func (a *App) exitGame() {
	a.seMu.Lock()
	s := a.sess
	a.seMu.Unlock()
	if s == nil {
		return
	}
	if s.pc {
		a.exitPC(s)
		return
	}
	pid := s.cmd.Process.Pid
	s.pauseMu.Lock()
	if s.suspended {
		resumeProcess(pid)
		s.suspended = false
	}
	s.pauseMu.Unlock()
	wait := func(d time.Duration) bool {
		select {
		case <-s.done:
			return true
		case <-time.After(d):
			return false
		}
	}
	if s.sys.Emu == "retroarch" {
		ra("QUIT")
		if wait(1500 * time.Millisecond) {
			return
		}
		focusProcess(pid) // a paused RetroArch may ignore commands until it has focus again
		time.Sleep(300 * time.Millisecond)
		ra("QUIT")
		if wait(4 * time.Second) {
			return
		}
	}
	if e := standalones[s.sys.Emu]; e != nil && e.save != nil { // where the game is now becomes Resume
		if err := a.saveAlone(e, s, "auto"); err != nil {
			logf("exit: %s: no state for Resume: %v", s.g.Title, err)
		}
	}
	closeProcessWindow(pid)
	if wait(4 * time.Second) {
		return
	}
	logf("exit: killing pid %d", pid)
	s.cmd.Process.Kill()
}

// ---------- core installer (runs only when asked from Settings) ----------

func (a *App) installMissingCores() {
	ok, want := a.installCores()
	a.emit("cores", map[string]any{"msg": "", "done": true, "installed": ok, "wanted": want})
}

func (a *App) installCores() (int, int) {
	h := a.health()
	need, _ := h["missingCores"].([]string)
	okN := 0
	for i, first := range need {
		// find the system's preference list for this core
		var prefs []string
		for _, s := range systems {
			if len(s.Cores) > 0 && s.Cores[0] == first {
				prefs = s.Cores
				break
			}
		}
		done := false
		for _, c := range prefs {
			a.emit("cores", map[string]any{"msg": fmt.Sprintf("Downloading %s (%d of %d)", c, i+1, len(need))})
			if err := a.installCore(c); err != nil {
				logf("core %s: %v", c, err)
				continue
			}
			done = true
			break
		}
		if done {
			okN++
		}
	}
	return okN, len(need)
}

func (a *App) installCore(core string) error {
	url := a.cfg.CoreURL + core + "_libretro.dll.zip"
	cl := &http.Client{Timeout: 120 * time.Second}
	resp, err := cl.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 200<<20))
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		if f.Mode().IsRegular() && strings.EqualFold(filepath.Base(f.Name), core+"_libretro.dll") {
			// Only this DLL is extracted from a core archive.
			if f.UncompressedSize64 > emulatorZIPLimit {
				return fmt.Errorf("core %s exceeds the ZIP extraction limit", core)
			}
			dst := a.corePath(core)
			if err := extractZIPFile(f, dst+".part"); err != nil {
				os.Remove(dst + ".part")
				return err
			}
			logf("core %s installed from %s", core, url)
			return os.Rename(dst+".part", dst)
		}
	}
	return errors.New("core dll not found in archive")
}

// canStatesAlone: a standalone emulator that Jollycade can tell to save and load.
func canStatesAlone(s *System) bool {
	e := standalones[s.Emu]
	return e != nil && e.save != nil
}

// saveAlone and loadAlone are saveSlot and loadSlot for a standalone emulator: the
// emulator writes or reads its own scratch file and the slot is Jollycade's copy.
func (a *App) saveAlone(e *standalone, s *Session, slot string) error {
	scratch, err := e.save(a, s)
	if err != nil {
		return err
	}
	s.scratch = scratch
	dst := a.statePath(s.g, slot)
	os.MkdirAll(filepath.Dir(dst), 0o755)
	if err := replaceFile(scratch, dst); err != nil {
		return err
	}
	now := time.Now()
	os.Chtimes(dst, now, now)
	if e.thumb != nil && e.thumb(dst, dst+".png") == nil {
		os.Chtimes(dst+".png", now, now)
	}
	return nil
}

func (a *App) loadAlone(e *standalone, s *Session, slot string) error {
	src := a.slotRead(s.g, slot)
	if !exists(src) {
		return errors.New("nothing is saved in that slot")
	}
	if s.scratch == "" { // find out which file the emulator reads by having it write one
		p, err := e.save(a, s)
		if err != nil {
			return err
		}
		s.scratch = p
	}
	if err := copyFile(src, s.scratch); err != nil {
		return err
	}
	return e.load(a, s)
}
