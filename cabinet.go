package main

// Settings that only make sense on a Polycade cabinet: the Polycade screensaver
// gallery, the control panel readout, shortcuts into Windows, and the reset tools.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- Polycade's screensaver gallery ----------

type plItem struct {
	URL  string
	Kind string // "video" or "image"
}

type playlist struct {
	ID    int
	Title string
	Items []plItem
}

var (
	catMu    sync.Mutex
	catList  = map[string][]playlist{}
	catAt    = map[string]time.Time{}
	catErr   = map[string]error{} // the last failed fetch, answered for a minute
	catErrAt = map[string]time.Time{}
)

func (a *App) polycadeAPI() string {
	if a.cfg.PolycadeAPI != "" {
		return strings.TrimRight(a.cfg.PolycadeAPI, "/")
	}
	return "https://api.polycade.com/api/v2"
}

// catalog asks Polycade's server for the screensaver list. The links in it
// stop working after an hour, so the list is kept for 20 minutes at most.
func (a *App) catalog() ([]playlist, error) { return a.catalogOf("Standard") }

// marquees is the same list for marquee displays: Polycade's decal sets.
func (a *App) marquees() ([]playlist, error) { return a.catalogOf("Marquee") }

// catMu is held across the fetch on purpose: callers that arrive meanwhile wait
// for that one request instead of starting their own. A failure is remembered
// for a minute, so with Polycade's server unreachable they do not then each wait
// out the 20-second timeout in turn.
func (a *App) catalogOf(format string) ([]playlist, error) {
	if !a.polycade() { // not a Polycade: its server is not asked for anything
		return nil, nil
	}
	catMu.Lock()
	defer catMu.Unlock()
	if catList[format] != nil && time.Since(catAt[format]) < 20*time.Minute {
		return catList[format], nil
	}
	if err := catErr[format]; err != nil && time.Since(catErrAt[format]) < time.Minute {
		return nil, err
	}
	out, err := a.fetchCatalog(format)
	if err != nil {
		catErr[format], catErrAt[format] = err, time.Now()
		return nil, err
	}
	catList[format], catAt[format] = out, time.Now()
	delete(catErr, format)
	return out, nil
}

func (a *App) fetchCatalog(format string) ([]playlist, error) {
	req, _ := http.NewRequest("GET", a.polycadeAPI()+"/playlist?format="+format, nil)
	req.Header.Set("User-Agent", "Jollycade/"+version)
	cl := &http.Client{Timeout: 20 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Polycade's server answered %s", resp.Status)
	}
	var r struct {
		Data struct {
			Rows []struct {
				ID      int    `json:"id"`
				Title   string `json:"title"`
				Content []struct {
					Index     int    `json:"playlistIndex"`
					URL       string `json:"url"`
					MediaItem struct {
						MediaType struct {
							MediaCategory struct {
								Name string `json:"name"`
							} `json:"mediaCategory"`
						} `json:"mediaType"`
					} `json:"mediaItem"`
				} `json:"content"`
			} `json:"rows"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&r); err != nil {
		return nil, err
	}
	// Media is fetched over https only. Plain http is taken just when the list itself was
	// asked for over plain http, which only a config.json pointing at a stand-in does.
	plain := strings.HasPrefix(a.cfg.PolycadeAPI, "http://")
	var out []playlist
	for _, row := range r.Data.Rows {
		p := playlist{ID: row.ID, Title: strings.TrimSpace(row.Title)}
		c := row.Content
		sort.SliceStable(c, func(i, j int) bool { return c[i].Index < c[j].Index })
		for _, it := range c {
			if !strings.HasPrefix(it.URL, "https://") && !(plain && strings.HasPrefix(it.URL, "http://")) {
				continue
			}
			k := "video"
			if strings.EqualFold(it.MediaItem.MediaType.MediaCategory.Name, "Image") {
				k = "image"
			}
			p.Items = append(p.Items, plItem{it.URL, k})
		}
		if len(p.Items) > 0 && p.Title != "" {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out, nil
}

func (a *App) saverDir(id int) string { return a.p("screensaver", "polycade", strconv.Itoa(id)) }
func (a *App) marqDir(id int) string  { return a.p("screensaver", "marquee", strconv.Itoa(id)) }

// mediaIn lists the pictures and videos in a folder. Telling which is which means opening every
// file (see mediaKind), and this is asked for each request a playing video makes, so the answer
// is kept for as long as the folder lists the same names, sizes and times.
func mediaIn(dir string) []saverFile {
	es, sum := readDirSum(dir)
	mediaMu.Lock()
	c, ok := mediaSeen[dir]
	mediaMu.Unlock()
	if ok && c.sum == sum {
		return append([]saverFile(nil), c.files...)
	}
	var files []saverFile
	for _, e := range es {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if k := mediaKind(p); k != "" {
			files = append(files, saverFile{p, k})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })
	mediaMu.Lock()
	mediaSeen[dir] = mediaList{sum, files}
	mediaMu.Unlock()
	return append([]saverFile(nil), files...)
}

type mediaList struct {
	sum   uint64
	files []saverFile
}

var (
	mediaMu   sync.Mutex
	mediaSeen = map[string]mediaList{}
)

// fetchSaver downloads one Polycade screensaver into the Jollycade folder. It
// writes into a side folder first so a half-finished download is never used.
func (a *App) fetchSaver(pl playlist) error { return a.fetchSet(pl, a.saverDir(pl.ID), "saverpick") }

var fetchMu sync.Mutex // one download at a time: a pick and the first-run download never write the same folder

// fetchSet downloads one set. Progress goes out as events named by `event`.
func (a *App) fetchSet(pl playlist, dst, event string) error {
	fetchMu.Lock()
	defer fetchMu.Unlock()
	if len(mediaIn(dst)) >= len(pl.Items) {
		return nil
	}
	tmp := dst + ".part"
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	for i, it := range pl.Items {
		ext := ".mp4"
		if it.Kind == "image" {
			ext = ".png"
		}
		f := filepath.Join(tmp, fmt.Sprintf("%02d%s", i+1, ext))
		if st, err := os.Stat(f); err == nil && st.Size() > 0 {
			continue
		}
		n := i
		err := fetchMedia(it.URL, f+".dl", func(done, total int64) {
			msg := fmt.Sprintf("Downloading %s", pl.Title)
			if len(pl.Items) > 1 {
				msg += fmt.Sprintf(" (%d of %d)", n+1, len(pl.Items))
			}
			if total > 0 {
				msg += fmt.Sprintf(", %d%%", done*100/total)
			}
			a.emit(event, map[string]any{"msg": msg})
		})
		if err != nil {
			return err
		}
		if err := os.Rename(f+".dl", f); err != nil {
			return err
		}
	}
	if exists(dst) { // an older, shorter copy: keep it, under another name
		os.Rename(dst, dst+".old-"+time.Now().Format("20060102-150405"))
	}
	return os.Rename(tmp, dst)
}

// fetchMedia downloads one picture or video and checks that it really is one.
// Like downloadFile it gives up when nothing arrives for downloadIdle: every download of a set
// waits behind fetchMu, and one that hung used to hold the rest for half an hour.
func fetchMedia(url, dst string, progress func(done, total int64)) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	idle := time.AfterFunc(downloadIdle, cancel) // also covers the wait for the server's first answer
	defer idle.Stop()
	stalled := func(err error) error {
		if ctx.Err() != nil {
			return fmt.Errorf("the download stopped (nothing arrived for %s)", downloadIdle)
		}
		return err
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	req.Header.Set("User-Agent", "Jollycade/"+version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return stalled(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("the download answered %s", resp.Status)
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	buf, done, last := make([]byte, 256<<10), int64(0), time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			idle.Reset(downloadIdle)
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				return werr
			}
			done += int64(n)
			if time.Since(last) > 700*time.Millisecond {
				last = time.Now()
				progress(done, resp.ContentLength)
			}
		}
		if rerr != nil {
			if !errors.Is(rerr, io.EOF) {
				out.Close()
				return stalled(rerr)
			}
			break
		}
	}
	if err := out.Close(); err != nil {
		return err
	}
	if resp.ContentLength > 0 && done != resp.ContentLength {
		return fmt.Errorf("the download stopped early (%d of %d bytes)", done, resp.ContentLength)
	}
	if mediaKind(dst) == "" {
		return errors.New("what came back is not a picture or a video")
	}
	return nil
}

// ---------- first run: bring every screensaver and marquee set onto this machine ----------

var (
	preMu   sync.Mutex
	preBusy bool
	preMsg  string
)

func preStatus() (bool, string) { preMu.Lock(); defer preMu.Unlock(); return preBusy, preMsg }

// prefetchSets downloads whatever is missing from Polycade's screensaver gallery and
// marquee sets. It runs once, on the first run, and again only when asked to (force)
// or when the first attempt did not finish, for example with no internet.
func (a *App) prefetchSets(force bool) {
	a.stMu.Lock()
	done := a.st.Fetched
	a.stMu.Unlock()
	if done && !force {
		return
	}
	preMu.Lock()
	if preBusy {
		preMu.Unlock()
		return
	}
	preBusy, preMsg = true, "Checking Polycade's gallery"
	preMu.Unlock()
	say := func(m string) {
		preMu.Lock()
		preMsg = m
		preMu.Unlock()
		a.emit("prefetch", map[string]any{"msg": m})
	}
	type job struct {
		format string
		id     int
		title  string
		dst    string
	}
	var jobs []job
	sav, err1 := a.catalog()
	mq, err2 := a.marquees()
	for _, p := range sav {
		if len(mediaIn(a.saverDir(p.ID))) < len(p.Items) {
			jobs = append(jobs, job{"Standard", p.ID, p.Title, a.saverDir(p.ID)})
		}
	}
	for _, p := range mq {
		if len(mediaIn(a.marqDir(p.ID))) < len(p.Items) {
			jobs = append(jobs, job{"Marquee", p.ID, p.Title, a.marqDir(p.ID)})
		}
	}
	failed := 0
	for i, j := range jobs {
		say(fmt.Sprintf("Downloading %d of %d: %s", i+1, len(jobs), j.title))
		// the list is asked for again as it ages, because its download links expire within the hour
		cat, err := a.catalogOf(j.format)
		var pl *playlist
		for k := range cat {
			if cat[k].ID == j.id {
				pl = &cat[k]
			}
		}
		if err == nil && pl != nil {
			err = a.fetchSet(*pl, j.dst, "prefetchfile")
		} else if err == nil {
			err = errors.New("no longer in the list")
		}
		if err != nil {
			failed++
			logf("prefetch %q: %v", j.title, err)
		}
	}
	ok := err1 == nil && err2 == nil && failed == 0
	if ok {
		a.stMu.Lock()
		a.st.Fetched = true
		a.saveStateUnlock()
	}
	logf("prefetch: %d sets wanted, %d failed, list errors: %v %v", len(jobs), failed, err1, err2)
	preMu.Lock()
	preBusy, preMsg = false, ""
	preMu.Unlock()
	a.emit("prefetch", map[string]any{"done": true, "ok": ok, "got": len(jobs) - failed, "failed": failed})
}

// ---------- the control panel readout ----------

type padState struct {
	On      bool   `json:"on"`
	Buttons uint16 `json:"buttons"`
	LT      uint8  `json:"lt"`
	RT      uint8  `json:"rt"`
	LX      int16  `json:"lx"`
	LY      int16  `json:"ly"`
}

var (
	padMu   sync.Mutex
	padSnap [4]padState
)

func setPad(i int, s padState) { padMu.Lock(); padSnap[i] = s; padMu.Unlock() }

// ---------- reset tools: everything is moved into backup, nothing is deleted ----------

func (a *App) backupDir(what string) (string, error) {
	d := a.p("backup", what+"-"+time.Now().Format("20060102-150405"))
	return d, os.MkdirAll(d, 0o755)
}

// moveAside moves the named files and folders out of root into a fresh backup folder.
func (a *App) moveAside(what, root string, names ...string) (string, int, error) {
	var have []string
	for _, n := range names {
		if exists(filepath.Join(root, n)) {
			have = append(have, n)
		}
	}
	if len(have) == 0 {
		return "", 0, nil
	}
	bk, err := a.backupDir(what)
	if err != nil {
		return "", 0, err
	}
	for _, n := range have {
		to := filepath.Join(bk, n)
		os.MkdirAll(filepath.Dir(to), 0o755)
		if err := os.Rename(filepath.Join(root, n), to); err != nil {
			return bk, 0, fmt.Errorf("could not move %s: %w", n, err)
		}
	}
	return bk, len(have), nil
}

func (a *App) gameRunning() bool {
	a.seMu.Lock()
	defer a.seMu.Unlock()
	return a.sess != nil || a.tool != nil
}

func (a *App) resetThing(what string) (string, error) {
	if a.gameRunning() {
		return "", errors.New("close the game first")
	}
	ra := a.retroArchDir()
	poly := ""
	if a.cfg.ImportFrom != "" {
		poly = filepath.Join(a.cfg.ImportFrom, "retroarch")
	}
	restore := func(names ...string) (n int) { // put Polycade's own copies back, where it has them
		if poly == "" {
			return
		}
		for _, name := range names {
			src := filepath.Join(poly, name)
			st, err := os.Stat(src)
			if err != nil {
				continue
			}
			if st.IsDir() {
				copyTree(src, filepath.Join(ra, name), false)
			} else if copyFile(src, filepath.Join(ra, name)) != nil {
				continue
			}
			n++
		}
		return
	}
	switch what {
	case "maps":
		bk, n, err := a.moveAside("controller-maps", ra, filepath.Join("config", "remaps"))
		if err != nil {
			return "", err
		}
		if restore(filepath.Join("config", "remaps")) > 0 {
			return "Controller maps are back to Polycade's. The old ones are in " + bk, nil
		}
		if n == 0 {
			return "There were no controller maps to reset.", nil
		}
		return "Controller maps cleared. The old ones are in " + bk, nil
	case "retroarch":
		bk, n, err := a.moveAside("retroarch-settings", ra, "retroarch.cfg", "retroarch-core-options.cfg", filepath.Join("config", "remaps"))
		if err != nil {
			return "", err
		}
		os.Rename(filepath.Join(ra, "config"), filepath.Join(bk, "config-rest")) // per-core overrides too; fine if absent
		if restore("retroarch.cfg", "retroarch-core-options.cfg", "config") > 0 {
			return "RetroArch is back to Polycade's settings. The old ones are in " + bk, nil
		}
		if n == 0 {
			return "RetroArch had no settings to reset.", nil
		}
		return "RetroArch will start with factory settings. The old ones are in " + bk, nil
	case "mame":
		bk, n, err := a.moveAside("mame-settings", a.cfg.MameDir, "cfg", "nvram", "mame.ini", "ui.ini", "plugin.ini")
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "MAME had no settings to reset.", nil
		}
		if a.cfg.ImportFrom != "" {
			for _, name := range []string{"mame.ini", "ui.ini", "plugin.ini"} {
				if src := filepath.Join(a.cfg.ImportFrom, "mame", name); exists(src) {
					copyFile(src, filepath.Join(a.cfg.MameDir, name))
				}
			}
		}
		return "MAME settings reset. The old ones are in " + bk, nil
	case "states":
		bk, n, err := a.moveAside("save-states", a.p("saves"), "states")
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "There were no save states.", nil
		}
		return "Save states cleared. They are in " + bk + " if you want them back.", nil
	}
	return "", errors.New("unknown reset")
}

// ---------- shortcuts into Windows ----------

var winPlaces = map[string][]string{
	"controllers": {"control.exe", "joy.cpl"},
	"bluetooth":   {"ms-settings:bluetooth"},
	"wifi":        {"ms-settings:network-wifi"},
	"sound":       {"ms-settings:sound"},
	"display":     {"ms-settings:display"},
	"update":      {"ms-settings:windowsupdate"},
}

func (a *App) openPlace(what string) error {
	switch what {
	case "arcade", "roms", "saves", "screensaver", "backup":
		dir := a.dir
		switch what {
		case "roms":
			roots := a.romRoots()
			if len(roots) == 0 {
				return errors.New("no ROM folder is set")
			}
			dir = roots[0]
		case "arcade":
		default:
			dir = a.p(what)
			os.MkdirAll(dir, 0o755)
		}
		return shellOpen(dir)
	case "retroarch": // RetroArch's own menu, for rebinding buttons, video and audio
		return a.runTool()
	}
	p, ok := winPlaces[what]
	if !ok {
		return errors.New("unknown place")
	}
	if len(p) == 1 {
		return shellOpen(p[0])
	}
	cmd := exec.Command(p[0], p[1:]...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// runTool opens RetroArch with no game so its menu can be used to change
// button layouts. Unlike a game launch, what is changed there is saved.
func (a *App) runTool() error {
	if !exists(a.raExe()) {
		return errors.New("RetroArch is not installed yet. Use Update Emulators first.")
	}
	a.seMu.Lock()
	if a.sess != nil || a.tool != nil {
		a.seMu.Unlock()
		return errors.New("something is already running")
	}
	ov := a.p("data", "retroarch-menu.cfg")
	os.WriteFile(ov, []byte("network_cmd_enable = \"true\"\nnetwork_cmd_port = \"55355\"\nconfig_save_on_exit = \"true\"\nvideo_fullscreen = \"true\"\nquit_press_twice = \"false\"\n"), 0o644)
	cmd := exec.Command(a.raExe(), "--menu", "--appendconfig", ov)
	cmd.Dir = a.retroArchDir()
	procAttr(cmd)
	if err := cmd.Start(); err != nil {
		a.seMu.Unlock()
		return err
	}
	a.tool = cmd
	a.seMu.Unlock()
	logf("tool: RetroArch menu opened (pid %d)", cmd.Process.Pid)
	a.emit("tool", map[string]any{"on": true})
	go func() {
		time.Sleep(1500 * time.Millisecond)
		focusProcess(cmd.Process.Pid)
	}()
	go func() {
		cmd.Wait()
		a.seMu.Lock()
		a.tool = nil
		a.seMu.Unlock()
		logf("tool: RetroArch menu closed")
		a.emit("tool", map[string]any{"on": false})
		focusUI()
	}()
	return nil
}

func (a *App) power(what string) error {
	if !isWindows {
		logf("power: %s (not on Windows, ignored)", what)
		return nil
	}
	arg, note := "/s", "Jollycade is shutting the cabinet down"
	if what == "restart" {
		arg, note = "/r", "Jollycade is restarting the cabinet"
	}
	cmd := exec.Command("shutdown.exe", arg, "/t", "5", "/c", note)
	procAttr(cmd)
	return cmd.Run()
}

// ---------- the marquee display ----------
//
// Only for cabinets with a second screen above the main one. A second window sits on that
// screen and shows the marquee art of whichever game is up: the one attract mode is on, the
// one whose page is open, the one being played. Nothing of this is drawn on the main screen.

// marqueeMotion finds a moving marquee for one game: a video or an animated picture in the art folder,
// else beside its marquee picture with the same name, else in the "marquee" folder next to the ROM. It is
// looked up when the marquee is shown, so a new file needs no rescan. The still picture stays in use
// everywhere else.
func (a *App) marqueeMotion(g *Game) string {
	if p := artFile(a.artFolder(), g, "marquees", motionExts...); p != "" && p != g.Marquee {
		return p
	}
	var bases []string
	if g.Marquee != "" && g.Marquee != g.Image { // a video beside the tile picture is a preview clip
		bases = append(bases, strings.TrimSuffix(g.Marquee, filepath.Ext(g.Marquee)))
	}
	if !isPC(g) {
		n := filepath.Base(g.Path)
		bases = append(bases, filepath.Join(filepath.Dir(g.Path), "marquee", strings.TrimSuffix(n, filepath.Ext(n))))
	}
	for _, b := range bases {
		for _, x := range motionExts {
			p := b + x
			if st, err := os.Stat(p); err == nil && !st.IsDir() && p != g.Marquee && p != g.Video {
				return p
			}
		}
	}
	return ""
}

// fileStamp changes when any of the files is replaced, so the browser cache never hides new art.
func fileStamp(paths ...string) string {
	s := ""
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil {
			s += strconv.FormatInt(st.ModTime().UnixNano(), 36) + "-" + strconv.FormatInt(st.Size(), 36)
		}
		s += "."
	}
	return s
}

func (a *App) marqueeState(id string) map[string]any {
	a.stMu.Lock()
	off, set, fill := a.st.NoMarq, a.st.MarqID, !a.st.MarqBorder
	a.stMu.Unlock()
	m := map[string]any{"id": "", "title": "", "art": false, "motion": "", "off": off, "fill": fill, "set": []any{}}
	if set != 0 { // the decal set shown while no game is up
		items := []any{}
		for i, f := range mediaIn(a.marqDir(set)) {
			items = append(items, map[string]any{"src": "marqset?i=" + strconv.Itoa(i), "kind": f.kind})
		}
		m["set"], m["setId"] = items, set
	}
	a.mu.RLock()
	g := a.byID[id]
	a.mu.RUnlock()
	if g != nil && !off {
		m["id"], m["title"], m["art"] = g.ID, g.Title, g.Marquee != ""
		mv := a.marqueeMotion(g)
		if mv != "" {
			m["motion"] = mediaKind(mv) // "video" or "image"
		}
		m["v"] = fileStamp(g.Marquee, mv)
	}
	return m
}

// showMarquee returns what it sent to the marquee display.
func (a *App) showMarquee(id string) map[string]any {
	a.seMu.Lock()
	a.marq = id
	a.seMu.Unlock()
	m := a.marqueeState(id)
	a.emit("marquee", m)
	return m
}

// ---------- routes ----------

func (a *App) cabinetRoutes(h func(string, http.HandlerFunc)) {
	reply := func(w http.ResponseWriter, msg string, err error) {
		m := map[string]any{"ok": err == nil, "msg": msg}
		if err != nil {
			m["error"] = err.Error()
		}
		writeJSON(w, m)
	}
	h("/api/savers", func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		mode, id, title, attract := a.st.SaverMode, a.st.SaverID, a.st.SaverTitle, a.st.Attract
		a.stMu.Unlock()
		_, src := a.chosenSaver()
		res := map[string]any{"mode": mode, "id": id, "title": title, "source": src, "attract": attract, "minutes": a.saverMinutes(),
			"own": len(mediaIn(a.p("screensaver"))), "folder": a.p("screensaver"), "list": []any{}}
		poly := a.polycade()
		if d := polycadeData(); poly && d != "" {
			res["polycadeNow"] = len(mediaIn(filepath.Join(d, "media")))
		}
		a.stMu.Lock()
		res["scene"] = a.st.SaverScene
		a.stMu.Unlock()
		scenes := []any{}
		for _, sc := range saverScenes {
			scenes = append(scenes, map[string]any{"id": sc.ID, "title": sc.Title, "about": sc.About})
		}
		res["polycade"], res["scenes"] = poly, scenes
		cat, err := a.catalog()
		if err != nil {
			res["error"] = "Could not reach Polycade's screensaver list: " + err.Error()
		}
		res["busy"], res["busyMsg"] = preStatus()
		list := []any{}
		for i, p := range cat {
			list = append(list, map[string]any{"id": p.ID, "title": p.Title, "count": len(p.Items), "kind": p.Items[0].Kind,
				"preview": "saverprev?i=" + strconv.Itoa(i), "have": len(mediaIn(a.saverDir(p.ID))) >= len(p.Items)})
		}
		res["list"] = list
		writeJSON(w, res)
	})
	// the preview plays the copy on disk when there is one, else straight from Polycade's storage
	h("/saverprev", func(w http.ResponseWriter, r *http.Request) {
		cat, err := a.catalog()
		i, _ := strconv.Atoi(r.URL.Query().Get("i"))
		if err != nil || i < 0 || i >= len(cat) {
			http.NotFound(w, r)
			return
		}
		if fs := mediaIn(a.saverDir(cat[i].ID)); len(fs) > 0 {
			http.ServeFile(w, r, fs[0].path)
			return
		}
		http.Redirect(w, r, cat[i].Items[0].URL, http.StatusFound)
	})
	h("/api/saverpick", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		mode := q.Get("mode")
		set := func(mode string, id int, title string) {
			a.stMu.Lock()
			a.st.SaverMode, a.st.SaverID, a.st.SaverTitle = mode, id, title
			a.saveStateUnlock()
		}
		switch mode {
		case "games", "folder", "current", "":
			set(mode, 0, "")
			reply(w, "", nil)
		case "scene": // one of Jollycade's own, or all of them in turn
			id := q.Get("scene")
			if id != "" && !sceneKnown(id) {
				reply(w, "", errors.New("no such screensaver"))
				return
			}
			a.stMu.Lock()
			a.st.SaverMode, a.st.SaverID, a.st.SaverTitle, a.st.SaverScene = "scene", 0, "", id
			a.saveStateUnlock()
			reply(w, "", nil)
		case "polycade":
			id, _ := strconv.Atoi(q.Get("id"))
			cat, err := a.catalog()
			if err != nil {
				reply(w, "", err)
				return
			}
			for _, p := range cat {
				if p.ID != id {
					continue
				}
				go func(p playlist) {
					if err := a.fetchSaver(p); err != nil {
						logf("screensaver %q: %v", p.Title, err)
						a.emit("saverpick", map[string]any{"done": true, "error": "Could not download " + p.Title + ": " + err.Error()})
						return
					}
					set("polycade", p.ID, p.Title)
					logf("screensaver set to %q (%d files)", p.Title, len(p.Items))
					a.emit("saverpick", map[string]any{"done": true, "msg": "Screensaver set to " + p.Title, "id": p.ID})
				}(p)
				reply(w, "", nil)
				return
			}
			reply(w, "", errors.New("that screensaver is no longer in Polycade's list"))
		default:
			reply(w, "", errors.New("unknown choice"))
		}
	})
	h("/api/marquee", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Has("id") {
			writeJSON(w, a.showMarquee(q.Get("id"))) // worked out once, not once to send and once to answer
			return
		}
		writeJSON(w, a.marqueeState(a.marqNow()))
	})
	h("/api/marquees", func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		id, title := a.st.MarqID, a.st.MarqTitle
		a.stMu.Unlock()
		res := map[string]any{"id": id, "title": title, "list": []any{}}
		cat, err := a.marquees()
		if err != nil {
			res["error"] = "Could not reach Polycade's marquee list: " + err.Error()
		}
		list := []any{}
		for i, p := range cat {
			list = append(list, map[string]any{"id": p.ID, "title": p.Title, "count": len(p.Items), "kind": p.Items[0].Kind,
				"preview": "marqprev?i=" + strconv.Itoa(i), "have": len(mediaIn(a.marqDir(p.ID))) >= len(p.Items)})
		}
		res["list"] = list
		writeJSON(w, res)
	})
	h("/marqprev", func(w http.ResponseWriter, r *http.Request) {
		cat, err := a.marquees()
		i, _ := strconv.Atoi(r.URL.Query().Get("i"))
		if err != nil || i < 0 || i >= len(cat) {
			http.NotFound(w, r)
			return
		}
		if fs := mediaIn(a.marqDir(cat[i].ID)); len(fs) > 0 {
			http.ServeFile(w, r, fs[0].path)
			return
		}
		http.Redirect(w, r, cat[i].Items[0].URL, http.StatusFound)
	})
	h("/marqset", func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		id := a.st.MarqID
		a.stMu.Unlock()
		fs := mediaIn(a.marqDir(id))
		i, _ := strconv.Atoi(r.URL.Query().Get("i"))
		if id == 0 || i < 0 || i >= len(fs) {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, fs[i].path)
	})
	h("/api/marqpick", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		set := func(id int, title string) {
			a.stMu.Lock()
			a.st.MarqID, a.st.MarqTitle = id, title
			a.saveStateUnlock()
			a.seMu.Lock()
			cur := a.marq
			a.seMu.Unlock()
			a.showMarquee(cur)
		}
		if id == 0 { // back to the plain sign
			set(0, "")
			reply(w, "", nil)
			return
		}
		cat, err := a.marquees()
		if err != nil {
			reply(w, "", err)
			return
		}
		for _, p := range cat {
			if p.ID != id {
				continue
			}
			go func(p playlist) {
				if err := a.fetchSet(p, a.marqDir(p.ID), "saverpick"); err != nil {
					logf("marquee %q: %v", p.Title, err)
					a.emit("saverpick", map[string]any{"done": true, "error": "Could not download " + p.Title + ": " + err.Error()})
					return
				}
				set(p.ID, p.Title)
				logf("marquee set to %q (%d files)", p.Title, len(p.Items))
				a.emit("saverpick", map[string]any{"done": true, "msg": "Marquee set to " + p.Title, "id": p.ID})
			}(p)
			reply(w, "", nil)
			return
		}
		reply(w, "", errors.New("that marquee is no longer in Polycade's list"))
	})
	h("/api/prefetch", func(w http.ResponseWriter, r *http.Request) {
		go a.prefetchSets(true)
		reply(w, "", nil)
	})
	h("/api/pads", func(w http.ResponseWriter, r *http.Request) {
		padMu.Lock()
		s := padSnap
		padMu.Unlock()
		writeJSON(w, map[string]any{"pads": s})
	})
	h("/api/open", func(w http.ResponseWriter, r *http.Request) {
		what := r.URL.Query().Get("what")
		if what == "need" { // the folder a system's missing BIOS, system software or keys go in
			n, _ := strconv.Atoi(r.URL.Query().Get("n"))
			err := a.openNeed(r.URL.Query().Get("sys"), n)
			logf("open the folder for %s: %v", r.URL.Query().Get("sys"), err)
			reply(w, "", err)
			return
		}
		err := a.openPlace(what)
		logf("open %s: %v", what, err)
		reply(w, "", err)
	})
	h("/api/reset", func(w http.ResponseWriter, r *http.Request) {
		what := r.URL.Query().Get("what")
		msg, err := a.resetThing(what)
		logf("reset %s: %s %v", what, msg, err)
		reply(w, msg, err)
	})
	h("/api/power", func(w http.ResponseWriter, r *http.Request) {
		what := r.URL.Query().Get("what")
		if what != "restart" && what != "off" {
			reply(w, "", errors.New("unknown"))
			return
		}
		reply(w, "", a.power(what))
	})
}
