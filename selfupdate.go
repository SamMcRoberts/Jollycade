package main

// Jollycade updating itself. About once a week it reads one small file, release/latest.json in
// its GitHub repository, which names the newest version, its zip and that zip's SHA-256. When
// that version is newer than this one, the menu says so. Update (Settings > General, or the
// notice itself) downloads the zip, checks it against the SHA-256, swaps Jollycade.exe and
// starts the new one. The old exe is moved to backup\versions. Once the new version has started,
// older copies there are removed: only the one just replaced is kept, to go back to.
//
// The check sends nothing but an ordinary web request for that file. "updateUrl" in config.json
// points it somewhere else (a fork, a test server); Settings > General > Weekly Update Check
// turns it off.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const updateBase = "https://raw.githubusercontent.com/SamMcRoberts/Jollycade/main/release/"
const updateEvery = 7 * 24 * time.Hour

// updateInfo is release/latest.json.
type updateInfo struct {
	Version string   `json:"version"`
	Zip     string   `json:"zip"`    // a file name next to latest.json, never a path or an address
	SHA256  string   `json:"sha256"` // of the zip, in hex
	Size    int64    `json:"size"`   // of the zip, in bytes
	Notes   []string `json:"notes"`  // a few short lines for the notice
}

var (
	reUpVer = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4}){1,3}$`)
	reUpZip = regexp.MustCompile(`^Jollycade-[0-9][0-9.]*\.zip$`)
	reUpSum = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

	selfExe    = os.Executable // replaced in tests
	relaunch   = startDetached // replaced in tests
	swapRename = os.Rename     // the renames that swap the exe; replaced in tests
)

// verNewer: is version a newer than b? Compared number by number, so 2.10.0 is newer than 2.9.1.
func verNewer(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		x, y := 0, 0
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func (a *App) updateURL(name string) string {
	base := updateBase
	if a.cfg.UpdateURL != "" {
		base = strings.TrimRight(a.cfg.UpdateURL, "/") + "/"
	}
	return base + name
}

// fetchUpdateInfo reads and checks latest.json. Anything odd in it is an error: this file decides
// what gets installed.
func (a *App) fetchUpdateInfo() (*updateInfo, error) {
	req, _ := http.NewRequest("GET", a.updateURL("latest.json"), nil)
	req.Header.Set("User-Agent", "Jollycade/"+version)
	cl := &http.Client{Timeout: 20 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("update list: HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	var in updateInfo
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, fmt.Errorf("update list: %v", err)
	}
	if !reUpVer.MatchString(in.Version) || !reUpZip.MatchString(in.Zip) || !reUpSum.MatchString(in.SHA256) || in.Size < 100000 || in.Size > 200<<20 {
		return nil, errors.New("update list: not in the expected form")
	}
	in.SHA256 = strings.ToLower(in.SHA256)
	if len(in.Notes) > 8 {
		in.Notes = in.Notes[:8]
	}
	for i, n := range in.Notes {
		if len(n) > 200 {
			in.Notes[i] = n[:200]
		}
	}
	return &in, nil
}

// checkUpdate looks for a newer version and remembers the answer. nil, nil: this one is current.
func (a *App) checkUpdate() (*updateInfo, error) {
	in, err := a.fetchUpdateInfo()
	a.stMu.Lock()
	a.st.UpdateChecked = time.Now().Unix()
	a.saveStateUnlock()
	if err != nil {
		logf("update check: %v", err)
		return nil, err
	}
	if !verNewer(in.Version, version) {
		in = nil
	}
	a.upMu.Lock()
	was := a.upAvail
	a.upAvail = in
	a.upMu.Unlock()
	if in == nil {
		logf("update check: %s is current", version)
		return nil, nil
	}
	logf("update check: %s is available (this is %s)", in.Version, version)
	if was == nil || was.Version != in.Version {
		a.emit("update", map[string]any{"version": in.Version, "notes": in.Notes})
	}
	return in, nil
}

// updateWatcher checks shortly after start when the last check is a week old, then keeps looking
// at the clock once an hour: a cabinet can stay on for months.
func (a *App) updateWatcher() {
	time.Sleep(40 * time.Second)
	for first := true; ; first = false {
		a.stMu.Lock()
		off, last, told := a.st.NoUpdateCheck, time.Unix(a.st.UpdateChecked, 0), a.st.UpdateTold
		a.stMu.Unlock()
		// a newer version was found before this start and put off: look again now, so Settings still offers it
		pending := first && told != "" && verNewer(told, version)
		if !off && (pending || time.Since(last) >= updateEvery) {
			a.checkUpdate()
		}
		time.Sleep(time.Hour)
	}
}

func (a *App) updateState() map[string]any {
	a.upMu.Lock()
	in, busy := a.upAvail, a.upBusy
	a.upMu.Unlock()
	a.stMu.Lock()
	m := map[string]any{"auto": !a.st.NoUpdateCheck, "checked": a.st.UpdateChecked, "told": a.st.UpdateTold, "busy": busy, "can": isWindows || os.Getenv("JOLLYCADE_FAKE_UPDATE") != ""}
	a.stMu.Unlock()
	if in != nil {
		m["version"], m["notes"] = in.Version, in.Notes
	}
	return m
}

func fileSHA256(p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// installUpdate downloads the newest version, checks it, swaps the exe and starts it. It returns
// once the new exe has been started; the caller then closes this one.
func (a *App) installUpdate() (string, error) {
	if !isWindows && os.Getenv("JOLLYCADE_FAKE_UPDATE") == "" {
		return "", errors.New("Jollycade can only update itself on Windows")
	}
	if a.session() != nil {
		return "", errors.New("Close the game first, then update")
	}
	a.upMu.Lock()
	if a.upBusy {
		a.upMu.Unlock()
		return "", errors.New("An update is already on its way")
	}
	a.upBusy = true
	a.upMu.Unlock()
	defer func() { a.upMu.Lock(); a.upBusy = false; a.upMu.Unlock() }()

	in, err := a.fetchUpdateInfo() // read again: what is installed is what the list names now
	if err != nil {
		return "", err
	}
	if !verNewer(in.Version, version) {
		return "", errors.New("Jollycade " + version + " is the newest version")
	}
	exe, err := selfExe()
	if err != nil {
		return "", err
	}
	work := a.p("data", "update")
	zipPath := filepath.Join(work, "update.zip") // fixed names: the next update writes over these
	a.status("Downloading Jollycade " + in.Version + "…")
	if err := downloadFile(a.updateURL(in.Zip), zipPath, nil); err != nil {
		return "", err
	}
	sum, n, err := fileSHA256(zipPath)
	if err != nil {
		return "", err
	}
	if n != in.Size || sum != in.SHA256 {
		return "", fmt.Errorf("the download does not match the published one (%d bytes, sha256 %s); nothing was changed", n, sum)
	}
	a.status("Installing Jollycade " + in.Version + "…")
	// A skipped entry (such as a symlink) must never pick up an older extracted exe.
	fresh, err := os.MkdirTemp(work, "new-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(fresh)
	if err := unzipLimited(zipPath, fresh, 512<<20); err != nil {
		return "", err
	}
	newExe := filepath.Join(fresh, "Jollycade", "Jollycade.exe")
	if !looksLikeExe(newExe) {
		return "", errors.New("the download has no usable Jollycade.exe in it; nothing was changed")
	}
	// Windows lets a running exe be moved, not written over. The new exe is first written next to
	// it under another name and flushed to disk. Only then is the running one moved aside and the
	// new one renamed into its place. Those are two renames, not a copy: a cabinet switched off at
	// the wall during an update never comes back to a half-written Jollycade.exe.
	bk := a.p("backup", "versions")
	if err := os.MkdirAll(bk, 0o755); err != nil {
		return "", err
	}
	staged := exe + ".new"
	if err := replaceFile(newExe, staged); err != nil {
		os.Remove(staged)
		return "", fmt.Errorf("could not write the new Jollycade.exe (%v); nothing was changed", err)
	}
	old := filepath.Join(bk, "Jollycade-"+version+"-"+time.Now().Format("20060102-150405")+".exe")
	if err := swapRename(exe, old); err != nil {
		os.Remove(staged)
		return "", fmt.Errorf("could not move the running Jollycade.exe aside: %v", err)
	}
	if err := swapRename(staged, exe); err != nil {
		if back := swapRename(old, exe); back != nil {
			return "", fmt.Errorf("the update failed (%v) and the old exe could not be put back (%v). It is at %s", err, back, old)
		}
		os.Remove(staged)
		return "", fmt.Errorf("could not put the new Jollycade.exe in place (%v); the old one was put back", err)
	}
	for _, f := range []string{"README.txt", "LICENSE.txt"} {
		if src := filepath.Join(fresh, "Jollycade", f); exists(src) {
			replaceFile(src, filepath.Join(filepath.Dir(exe), f))
		}
	}
	a.stMu.Lock()
	a.st.UpdatedFrom = version
	a.saveStateUnlock()
	logf("update: %s installed over %s; the old exe is %s", in.Version, version, old)
	a.status("")
	relaunch(exe)
	return in.Version, nil
}

// reOldExe: the name installUpdate gives the exe it moves aside. Nothing else in backup\versions is touched.
var reOldExe = regexp.MustCompile(`^Jollycade-[0-9]+(\.[0-9]+){1,3}-([0-9]{8}-[0-9]{6})\.exe$`)

// pruneOldExes removes the exes earlier updates left in backup\versions, keeping the newest
// `keep` of them by the date in their names. It runs at the first start after an update, so the
// copy kept is the version that was just replaced, and only once the new one has shown it starts.
func (a *App) pruneOldExes(keep int) {
	dir := a.p("backup", "versions")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type old struct{ name, stamp string }
	var olds []old
	for _, e := range ents {
		if m := reOldExe.FindStringSubmatch(e.Name()); m != nil && e.Type().IsRegular() {
			olds = append(olds, old{e.Name(), m[2]})
		}
	}
	sort.Slice(olds, func(i, j int) bool { return olds[i].stamp > olds[j].stamp })
	for i, o := range olds {
		if i < keep {
			continue
		}
		if err := os.Remove(filepath.Join(dir, o.name)); err != nil {
			logf("update: could not remove the old %s: %v", o.name, err)
		} else {
			logf("update: removed the old %s", o.name)
		}
	}
}

// looksLikeExe: a Windows program of a believable size.
func looksLikeExe(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() < 1<<20 {
		return false
	}
	var mz [2]byte
	_, err = io.ReadFull(f, mz[:])
	return err == nil && mz == [2]byte{'M', 'Z'}
}

func (a *App) updateRoutes(h func(string, http.HandlerFunc)) {
	// what is known, with ?check=1 to look now, ?auto=0|1 for the weekly check, ?told=<version> once the notice was shown
	h("/api/upcheck", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		a.stMu.Lock()
		if v := q.Get("auto"); v != "" {
			a.st.NoUpdateCheck = v != "1"
			a.saveState()
		}
		if v := q.Get("told"); reUpVer.MatchString(v) {
			a.st.UpdateTold = v
			a.saveState()
		}
		a.stMu.Unlock()
		res := map[string]any{"ok": true}
		if q.Get("check") == "1" {
			if _, err := a.checkUpdate(); err != nil {
				res["ok"], res["error"] = false, "Could not reach the update list. Check the network connection."
			}
		}
		res["update"] = a.updateState()
		writeJSON(w, res)
	})
	h("/api/upinstall", func(w http.ResponseWriter, r *http.Request) { // behind the lock, like everything that updates
		if a.session() != nil {
			writeJSON(w, map[string]any{"ok": false, "error": "Close the game first, then update."})
			return
		}
		writeJSON(w, map[string]any{"ok": true})
		go func() {
			ver, err := a.installUpdate()
			if err != nil {
				logf("update: %v", err)
				a.status("")
				a.emit("state", map[string]any{"ok": false, "msg": "Update failed: " + err.Error()})
				return
			}
			a.emit("state", map[string]any{"ok": true, "msg": "Jollycade " + ver + " is installed. Restarting…"})
			time.Sleep(600 * time.Millisecond)
			quitUI()
		}()
	})
}
