package main

// PC game stores. Games installed through Steam, the Xbox app and GOG are listed as three extra systems.
// Jollycade only reads what those stores wrote on this PC (manifests, registry entries, their own cached art);
// it never signs in to anything and never touches the stores' files.

import (
	"encoding/xml"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

type pcPkg struct{ FullName, Root, DisplayName string } // an installed Store / Xbox package
type gogEntry struct{ ID, Name, Exe, Dir, WorkDir, Args, DependsOn string }

var reVdfKV = regexp.MustCompile(`"([^"\\]*(?:\\.[^"\\]*)*)"[ \t]+"([^"\\]*(?:\\.[^"\\]*)*)"`)
var rePCMarks = strings.NewReplacer("™", "", "®", "", "©", "", "\u00a0", " ")

var vdfEscapes = strings.NewReplacer(`\\`, `\`, `\"`, `"`)

func vdfUnescape(s string) string { return vdfEscapes.Replace(s) }

// vdfFirst returns the first value of each key in a Valve key/value file, keys lower-cased.
func vdfFirst(b []byte) map[string]string {
	m := map[string]string{}
	for _, x := range reVdfKV.FindAllSubmatch(b, -1) {
		k := strings.ToLower(string(x[1]))
		if _, ok := m[k]; !ok {
			m[k] = vdfUnescape(string(x[2]))
		}
	}
	return m
}

func pcGame(sys, key, title, path string, dirs ...string) *Game {
	title = strings.Join(strings.Fields(rePCMarks.Replace(title)), " ")
	g := &Game{ID: gameID(sys + ":" + key), Sys: sys, Path: path, Title: title, Dirs: dirs}
	g.Key = normKey(title)
	g.Sort = g.Key + " 5000"
	return g
}

// ---------- Steam ----------

var reSteamTool = regexp.MustCompile(`(?i)^(proton\b|steam linux runtime|steamworks common|steamvr$|steam controller configs)`)

func steamLibraries(root string) []string {
	libs := []string{root}
	for _, f := range []string{filepath.Join(root, "steamapps", "libraryfolders.vdf"), filepath.Join(root, "config", "libraryfolders.vdf")} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, x := range reVdfKV.FindAllSubmatch(b, -1) {
			if strings.EqualFold(string(x[1]), "path") {
				libs = append(libs, filepath.Clean(filepath.FromSlash(vdfUnescape(string(x[2])))))
			}
		}
	}
	seen := map[string]bool{}
	out := []string{}
	for _, l := range libs {
		if k := strings.ToLower(l); !seen[k] {
			seen[k] = true
			out = append(out, l)
		}
	}
	return out
}

func steamGames(root string) []*Game {
	var out []*Game
	seen := map[string]bool{}
	for _, lib := range steamLibraries(root) {
		apps := filepath.Join(lib, "steamapps")
		es, err := os.ReadDir(apps)
		if err != nil {
			continue
		}
		for _, e := range es {
			n := strings.ToLower(e.Name())
			if e.IsDir() || !strings.HasPrefix(n, "appmanifest_") || !strings.HasSuffix(n, ".acf") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(apps, e.Name()))
			if err != nil {
				continue
			}
			m := vdfFirst(b)
			id, name, inst := m["appid"], m["name"], m["installdir"]
			flags, _ := strconv.Atoi(m["stateflags"])
			if id == "" || name == "" || inst == "" || flags&4 == 0 || seen[id] || id == "228980" || reSteamTool.MatchString(name) {
				continue // 4 = fully installed; 228980 = the shared redistributables
			}
			dir := filepath.Join(apps, "common", inst)
			if !exists(dir) {
				continue
			}
			seen[id] = true
			g := pcGame("steam", id, name, "steam://rungameid/"+id, dir)
			g.Image, g.Marquee = steamArt(root, id)
			out = append(out, g)
		}
	}
	return out
}

// steamArt finds the pictures Steam already downloaded for its own library view. Steam has used two layouts.
func steamArt(root, id string) (image, logo string) {
	base := filepath.Join(root, "appcache", "librarycache")
	found := map[string]string{}
	for _, n := range []string{"header.jpg", "library_header.jpg", "library_hero.jpg", "library_600x900.jpg", "logo.png"} {
		if p := filepath.Join(base, id+"_"+n); exists(p) {
			found[n] = p
		}
	}
	sub := filepath.Join(base, id)
	if es, err := os.ReadDir(sub); err == nil {
		for _, e := range es {
			if !e.IsDir() {
				if _, ok := found[strings.ToLower(e.Name())]; !ok {
					found[strings.ToLower(e.Name())] = filepath.Join(sub, e.Name())
				}
				continue
			}
			es2, _ := os.ReadDir(filepath.Join(sub, e.Name()))
			for _, f := range es2 {
				if _, ok := found[strings.ToLower(f.Name())]; !ok && !f.IsDir() {
					found[strings.ToLower(f.Name())] = filepath.Join(sub, e.Name(), f.Name())
				}
			}
		}
	}
	for _, n := range []string{"header.jpg", "library_header.jpg", "library_hero.jpg", "library_600x900.jpg"} {
		if found[n] != "" {
			image = found[n]
			break
		}
	}
	return image, found["logo.png"]
}

// ---------- Xbox app (Microsoft Store games) ----------

type msGameConfig struct {
	Identity struct {
		Name string `xml:"Name,attr"`
	} `xml:"Identity"`
	Exes []struct {
		Name string `xml:"Name,attr"`
		ID   string `xml:"Id,attr"`
	} `xml:"ExecutableList>Executable"`
	Shell struct {
		Name   string `xml:"DefaultDisplayName,attr"`
		Splash string `xml:"SplashScreenImage,attr"`
		Big    string `xml:"Square480x480Logo,attr"`
		Mid    string `xml:"Square150x150Logo,attr"`
		Store  string `xml:"StoreLogo,attr"`
	} `xml:"ShellVisuals"`
}
type appxManifest struct {
	Apps []struct {
		ID string `xml:"Id,attr"`
	} `xml:"Applications>Application"`
}

// xmlText returns a config file as UTF-8 whatever it was saved as.
func xmlText(b []byte) []byte {
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		}
		return []byte(strings.Replace(string(utf16.Decode(u)), `encoding="utf-16"`, `encoding="utf-8"`, 1))
	}
	return []byte(strings.TrimPrefix(string(b), "\xef\xbb\xbf"))
}

// familyName turns "Name_1.2.3.4_x64__abc123" into "Name_abc123", the name Windows launches a package by.
func familyName(full string) string {
	p := strings.Split(full, "_")
	if len(p) < 5 {
		return ""
	}
	return p[0] + "_" + p[len(p)-1]
}

// packageLogo resolves a logo path from a manifest: the file itself, or its best ".scale-NNN" variant.
func packageLogo(root, rel string) string {
	if rel == "" {
		return ""
	}
	p := filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(rel, `\`, "/")))
	if exists(p) {
		return p
	}
	ext := filepath.Ext(p)
	pre := strings.ToLower(strings.TrimSuffix(filepath.Base(p), ext) + ".scale-")
	best, bestN := "", -1
	es, _ := os.ReadDir(filepath.Dir(p))
	for _, e := range es {
		n := strings.ToLower(e.Name())
		if strings.HasPrefix(n, pre) && strings.HasSuffix(n, strings.ToLower(ext)) {
			if v, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(n, pre), strings.ToLower(ext))); err == nil && v > bestN {
				best, bestN = filepath.Join(filepath.Dir(p), e.Name()), v
			}
		}
	}
	return best
}

// xboxGames keeps the packages that carry MicrosoftGame.config, the file every Xbox-app game ships with.
// extra maps a package identity name to another folder its files live in (the X:\XboxGames copy).
func xboxGames(pkgs []pcPkg, extra map[string]string) []*Game {
	var out []*Game
	seen := map[string]bool{}
	for _, pk := range pkgs {
		fam := familyName(pk.FullName)
		if fam == "" || pk.Root == "" || seen[fam] {
			continue
		}
		b, err := os.ReadFile(filepath.Join(pk.Root, "MicrosoftGame.config"))
		if err != nil {
			continue
		}
		var c msGameConfig
		if xml.Unmarshal(xmlText(b), &c) != nil {
			continue
		}
		appID := "Game"
		if len(c.Exes) > 0 && c.Exes[0].ID != "" {
			appID = c.Exes[0].ID
		}
		if mb, err := os.ReadFile(filepath.Join(pk.Root, "AppxManifest.xml")); err == nil {
			var m appxManifest
			if xml.Unmarshal(xmlText(mb), &m) == nil && len(m.Apps) > 0 && m.Apps[0].ID != "" {
				appID = m.Apps[0].ID
			}
		}
		title := c.Shell.Name
		indirect := func(s string) bool {
			return s == "" || strings.HasPrefix(s, "ms-resource:") || strings.HasPrefix(s, "@{")
		}
		if indirect(title) {
			title = pk.DisplayName
		}
		if indirect(title) {
			continue // no readable name: not worth a blank tile
		}
		seen[fam] = true
		dirs := []string{pk.Root}
		if d := extra[strings.ToLower(c.Identity.Name)]; d != "" && !strings.EqualFold(d, pk.Root) {
			dirs = append(dirs, d)
		}
		g := pcGame("xboxapp", fam, title, `shell:AppsFolder\`+fam+"!"+appID, dirs...)
		for _, rel := range []string{c.Shell.Splash, c.Shell.Big, c.Shell.Mid, c.Shell.Store} {
			if p := packageLogo(pk.Root, rel); p != "" {
				g.Image = p
				break
			}
		}
		out = append(out, g)
	}
	return out
}

// xboxGameFolders finds X:\XboxGames\<game>\Content folders and the package each one belongs to.
func xboxGameFolders() map[string]string {
	m := map[string]string{}
	for _, root := range fixedDrives() { // only local disks: empty card readers and lost network drives can stall for seconds
		base := root + `XboxGames`
		es, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range es {
			dir := filepath.Join(base, e.Name(), "Content")
			b, err := os.ReadFile(filepath.Join(dir, "MicrosoftGame.config"))
			if err != nil {
				continue
			}
			var cfg msGameConfig
			if xml.Unmarshal(xmlText(b), &cfg) == nil && cfg.Identity.Name != "" {
				m[strings.ToLower(cfg.Identity.Name)] = dir
			}
		}
	}
	return m
}

// ---------- GOG ----------

func gogGames(entries []gogEntry) []*Game {
	var out []*Game
	seen := map[string]bool{}
	for _, e := range entries {
		if e.DependsOn != "" || e.Name == "" || e.Exe == "" || seen[e.ID] || !exists(e.Exe) {
			continue // dependsOn marks DLC
		}
		seen[e.ID] = true
		dir := e.Dir
		if dir == "" {
			dir = filepath.Dir(e.Exe)
		}
		g := pcGame("gog", e.ID, e.Name, e.Exe, dir)
		g.Exe, g.Args, g.Work = e.Exe, e.Args, e.WorkDir
		out = append(out, g)
	}
	return out
}

// ---------- library ----------

func isPC(g *Game) bool { s := systemByID[g.Sys]; return s != nil && s.Emu == "pc" }

func (a *App) scanPC() []*Game {
	if a.cfg.NoPC {
		return nil
	}
	t0 := time.Now()
	var out []*Game
	root := steamRoot()
	nS, nX, nG := 0, 0, 0
	if root != "" {
		s := steamGames(root)
		nS = len(s)
		if art := a.artFolder(); art != "" {
			for _, g := range s {
				find := func(g *Game, kind string, exts ...string) string { return artFile(art, g, kind, exts...) }
				applyArt(g, find)
				applyTileMotion(g, find)
			}
		}
		out = append(out, s...)
	}
	pk := storePackages()
	x := xboxGames(pk, xboxGameFolders())
	nX = len(x)
	out = append(out, x...)
	gg := gogGames(gogInstalled())
	nG = len(gg)
	out = append(out, gg...)
	logf("pc: steam %d (in %q), xbox %d (of %d store packages), gog %d, in %s", nS, root, nX, len(pk), nG, time.Since(t0).Round(time.Millisecond))
	return out
}

// withPC returns the ROM games in the list plus a fresh scan of the PC stores, de-duped and sorted.
func (a *App) withPC(games []*Game) []*Game { return a.mergePC(games, a.scanPC()) }

// mergePC is the library with its store games replaced by pc. Every game goes in as a copy:
// mergeGames marks the best version of each game (markPrimaries), and the games passed in may be
// the very ones the menu is showing and other requests are reading.
func (a *App) mergePC(games, pc []*Game) []*Game {
	out := make([]*Game, 0, len(games)+len(pc))
	seen := map[string]bool{}
	for _, g := range games {
		if !isPC(g) {
			c := *g
			out = append(out, &c)
			seen[g.ID] = true
		}
	}
	add := make([]*Game, len(pc))
	for i, g := range pc {
		c := *g
		add[i] = &c
	}
	return a.mergeGames(out, seen, add)
}

func (a *App) mergeGames(out []*Game, seen map[string]bool, add []*Game) []*Game {
	for _, g := range add {
		if !seen[g.ID] {
			seen[g.ID] = true
			out = append(out, g)
		}
	}
	markPrimaries(out)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Sort < out[j].Sort })
	return out
}

// withPCList is withPC with a given list of store games (used by tests).
func (a *App) withPCList(pc []*Game) []*Game { return a.mergeGames(nil, map[string]bool{}, pc) }

// refreshPC re-reads the stores without rescanning the ROM folders.
// It returns the store games it found.
func (a *App) refreshPC() []*Game {
	a.pcMu.Lock()
	defer a.pcMu.Unlock()
	a.mu.RLock()
	cur, unk := a.games, a.unk
	a.mu.RUnlock()
	pc := a.scanPC()
	games := a.mergePC(cur, pc)
	a.setGames(games, unk)
	a.emit("library", map[string]any{"count": len(games)})
	return pc
}

// ---------- running a PC game ----------

func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	q := false
	for _, r := range s {
		switch {
		case r == '"':
			q = !q
		case r == ' ' && !q:
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

const pcStartWait = 3 * time.Minute

// launchPC starts a store game. Caller holds seMu and has checked no game is running.
func (a *App) launchPC(g *Game, sys *System) error {
	if len(g.Dirs) == 0 || !exists(g.Dirs[0]) {
		return errors.New("that game is no longer installed. Rescan the library")
	}
	var err error
	if g.Sys == "gog" {
		cmd := exec.Command(g.Exe, splitArgs(g.Args)...)
		cmd.Dir = firstNonEmpty(g.Work, filepath.Dir(g.Exe))
		if err = cmd.Start(); err == nil {
			go cmd.Wait()
		}
	} else {
		err = shellOpen(g.Path)
	}
	logf("launch: %s %s (%v)", sys.Name, g.Path, err)
	if err != nil {
		return err
	}
	s := &Session{g: g, sys: sys, pc: true, started: time.Now(), done: make(chan struct{}), cancel: make(chan struct{})}
	a.sess = s
	a.countPlay(g.ID)
	a.emit("session", map[string]any{"state": "running", "session": s.info()})
	go a.watchPC(s)
	return nil
}

// watchPC decides when a store game has ended: when no program from its install folder is running any more.
func (a *App) watchPC(s *Session) {
	seen, failed := false, false
	var gone time.Time
loop:
	for {
		select {
		case <-s.cancel:
			break loop
		case <-time.After(time.Second):
		}
		pids := pidsUnder(s.g.Dirs)
		s.pidMu.Lock()
		s.pids = pids
		s.pidMu.Unlock()
		switch {
		case len(pids) > 0:
			seen, gone = true, time.Time{}
		case !seen:
			if time.Since(s.started) > pcStartWait {
				failed = true
				break loop
			}
		case gone.IsZero():
			gone = time.Now()
		case time.Since(gone) > 3*time.Second:
			break loop
		}
	}
	a.seMu.Lock()
	if a.sess == s {
		a.sess = nil
	}
	a.seMu.Unlock()
	close(s.done) // after the session is cleared: whoever waits on done can start the next game at once
	logf("exit: %s after %s (started: %v)", s.g.Title, time.Since(s.started).Round(time.Second), seen)
	if seen {
		a.addPlaytime(s.g.ID, time.Since(s.started))
	}
	ev := map[string]any{"state": "ended", "id": s.g.ID}
	if failed {
		ev["failed"] = true
		ev["msg"] = "The game did not start."
		ev["log"] = s.sys.Name + " did not start it within three minutes. It may be updating or waiting for an answer in " + s.sys.Name + "."
	}
	focusUI()
	a.emit("session", ev)
}

func (s *Session) livePIDs() []int {
	s.pidMu.Lock()
	defer s.pidMu.Unlock()
	return append([]int(nil), s.pids...)
}

// exitPC asks the game's windows to close, then ends whatever is left.
func (a *App) exitPC(s *Session) {
	wait := func(d time.Duration) bool {
		select {
		case <-s.done:
			return true
		case <-time.After(d):
			return false
		}
	}
	pids := pidsUnder(s.g.Dirs)
	if len(pids) == 0 {
		s.cancelOnce.Do(func() { close(s.cancel) }) // two quick Exit presses run this twice at once
		return
	}
	for _, p := range pids {
		closeProcessWindow(p)
	}
	if wait(10 * time.Second) {
		return
	}
	for _, p := range pidsUnder(s.g.Dirs) {
		logf("exit: ending pid %d", p)
		killPID(p)
	}
}

func (a *App) countPlay(id string) {
	a.stMu.Lock()
	ps := a.st.Plays[id]
	if ps == nil {
		ps = &PlayStat{}
		a.st.Plays[id] = ps
	}
	ps.N++
	ps.Last = time.Now().Unix()
	a.saveStateUnlock()
}
