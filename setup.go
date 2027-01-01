package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ---------- folder names ----------

var reAN = regexp.MustCompile(`[^a-z0-9]+`)

func normName(s string) string { return reAN.ReplaceAllString(strings.ToLower(s), "") }

// other names people give their ROM folders
var folderAliases = map[string]string{
	"arcade": "mame", "mame2003": "mame", "mame2003plus": "mame", "mame2010": "mame", "fba": "fbneo", "fbn": "fbneo", "finalburnneo": "fbneo", "finalburn": "fbneo",
	"cps": "cps1", "capcom": "cps1", "neogeoaes": "neogeo", "neogeomvs": "neogeo", "famicom": "nes", "nintendo": "nes", "nintendoentertainmentsystem": "nes",
	"sfc": "snes", "superfamicom": "snes", "supernintendo": "snes", "supernes": "snes", "nintendo64": "n64", "gameboy": "gb", "gameboycolor": "gbc",
	"gameboyadvance": "gba", "gbadvance": "gba", "nintendods": "nds", "ds": "nds", "vb": "virtualboy", "gw": "gameandwatch", "famicomdisksystem": "fds",
	"segagenesis": "genesis", "md": "megadrive", "segamegadrive": "megadrive", "sms": "mastersystem", "segamastersystem": "mastersystem", "gg": "gamegear",
	"segagamegear": "gamegear", "sg1000": "sg-1000", "32x": "sega32x", "sega32": "sega32x", "megacd": "segacd", "segamegacd": "segacd", "scd": "segacd",
	"dc": "dreamcast", "segadreamcast": "dreamcast", "playstation": "psx", "ps1": "psx", "psone": "psx", "playstation1": "psx", "playstationportable": "psp",
	"pce": "pcengine", "turbografx16": "tg16", "turbografx": "tg16", "tgfx16": "tg16", "supergrafx": "sgfx", "neogeocd": "neocd", "neogeopocket": "ngp",
	"neogeopocketcolor": "ngpc", "ngc": "ngpc", "panasonic3do": "3do", "a2600": "atari2600", "2600": "atari2600", "vcs": "atari2600", "a5200": "atari5200",
	"5200": "atari5200", "a7800": "atari7800", "7800": "atari7800", "atari8bit": "atari800", "atarixl": "atari800", "lynx": "atarilynx", "st": "atarist",
	"commodoreamiga": "amiga", "cd32": "amigacd32", "commodore64": "c64", "cpc": "amstradcpc", "gx4000": "amstradgx4000", "spectrum": "zxspectrum", "zx": "zxspectrum",
	"msx1": "msx", "colecovision": "coleco", "intv": "intellivision", "odyssey2": "odyssey", "o2em": "odyssey", "videopac": "odyssey", "bor": "openbor",
	"apple2e": "apple2", "appleiie": "apple2", "apple2plus": "apple2", "iigs": "apple2gs", "2gs": "apple2gs",
}

func (a *App) resolveFolder(full string) *System {
	if id := a.folderSystem(full); id != "" && systemByID[id] != nil && systemByID[id].Emu != "pc" {
		return systemByID[id]
	}
	name := filepath.Base(full)
	if s := systemByID[strings.ToLower(name)]; s != nil && s.Emu != "pc" {
		return s
	}
	n := normName(name)
	if id, ok := folderAliases[n]; ok {
		return systemByID[id]
	}
	for i := range systems {
		if systems[i].Emu == "pc" { // store libraries are read from the stores, never from a ROM folder
			continue
		}
		if normName(systems[i].ID) == n || normName(systems[i].Name) == n {
			return &systems[i]
		}
	}
	return nil
}

// ---------- folder browser (for picking the ROM folder with the stick) ----------

func (a *App) hBrowse(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	res := map[string]any{"path": p}
	dirs := []string{}
	if p == "" {
		for c := 'A'; c <= 'Z'; c++ {
			d := string(c) + `:\`
			if _, err := os.Stat(d); err == nil {
				dirs = append(dirs, d)
			}
		}
		if len(dirs) == 0 {
			dirs = append(dirs, "/")
		}
		res["dirs"] = dirs
		writeJSON(w, res)
		return
	}
	ents, _ := os.ReadDir(p)
	found := 0
	for _, e := range ents {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(e.Name(), "$") {
			dirs = append(dirs, e.Name())
			if full := filepath.Join(p, e.Name()); !strings.EqualFold(full, a.dir) && a.resolveFolder(full) != nil { // Jollycade's own folder is not a game system
				found++
			}
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i]) < strings.ToLower(dirs[j]) })
	parent := filepath.Dir(p)
	if parent == p {
		parent = ""
	}
	res["dirs"], res["parent"], res["systems"] = dirs, parent, found
	writeJSON(w, res)
}

func (a *App) setupRoutes(h func(string, http.HandlerFunc)) {
	ok := func(w http.ResponseWriter) { writeJSON(w, map[string]any{"ok": true}) }
	h("/api/browse", a.hBrowse)
	h("/api/roms", func(w http.ResponseWriter, r *http.Request) {
		if p := r.URL.Query().Get("set"); p != "" {
			a.setRomRoots([]string{p})
			go a.rescan()
		}
		ok(w)
	})
	h("/api/artfolder", func(w http.ResponseWriter, r *http.Request) { // ?set=<folder>, empty for none
		if q := r.URL.Query(); q.Has("set") {
			a.setArtFolder(q.Get("set"))
			go func() { a.refreshPC(); a.rescan() }()
		}
		ok(w)
	})
	h("/api/assign", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if s := systemByID[q.Get("sys")]; s != nil && s.Emu != "pc" && q.Get("path") != "" {
			a.setFolderSystem(q.Get("path"), q.Get("sys"))
			go a.rescan()
		}
		ok(w)
	})
	h("/api/setupdone", func(w http.ResponseWriter, r *http.Request) {
		a.stMu.Lock()
		a.st.Setup = true
		a.saveStateUnlock()
		go ensureShortcut()
		ok(w)
	})
	h("/api/install", func(w http.ResponseWriter, r *http.Request) {
		err := a.installSelf()
		res := map[string]any{"ok": err == nil}
		if err != nil {
			res["error"] = err.Error()
		}
		writeJSON(w, res)
		if err == nil {
			go func() { time.Sleep(300 * time.Millisecond); quitUI() }()
		}
	})
	h("/api/uninstall", func(w http.ResponseWriter, r *http.Request) {
		setAutostart(false) // also puts Polycade's own startup entry back
		removeShortcut()
		logf("uninstall: startup entry and Start menu shortcut removed")
		ok(w)
		go func() { time.Sleep(300 * time.Millisecond); quitUI() }()
	})
}

const installDir = `C:\Jollycade`

// canInstall: offered on first run when the exe was started from somewhere else (Downloads, a USB stick).
func (a *App) canInstall() bool {
	return isWindows && !strings.EqualFold(a.dir, installDir) && !exists(filepath.Join(installDir, "Jollycade.exe"))
}

func (a *App) installSelf() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	target := filepath.Join(installDir, "Jollycade.exe")
	if err := copyFile(exe, target); err != nil {
		return err
	}
	for _, f := range []string{"README.txt", "LICENSE.txt"} {
		if exists(filepath.Join(a.dir, f)) {
			copyFile(filepath.Join(a.dir, f), filepath.Join(installDir, f))
		}
	}
	logf("install: copied to %s", target)
	startDetached(target)
	return nil
}

// ---------- optional box art from libretro's thumbnail collection on GitHub ----------

var thumbSys = map[string]string{
	"nes": "Nintendo - Nintendo Entertainment System", "nesh": "Nintendo - Nintendo Entertainment System", "fds": "Nintendo - Family Computer Disk System",
	"snes": "Nintendo - Super Nintendo Entertainment System", "n64": "Nintendo - Nintendo 64", "gb": "Nintendo - Game Boy", "gbc": "Nintendo - Game Boy Color",
	"gba": "Nintendo - Game Boy Advance", "nds": "Nintendo - Nintendo DS", "virtualboy": "Nintendo - Virtual Boy",
	"genesis": "Sega - Mega Drive - Genesis", "megadrive": "Sega - Mega Drive - Genesis", "megadrive-japan": "Sega - Mega Drive - Genesis", "genh": "Sega - Mega Drive - Genesis",
	"mastersystem": "Sega - Master System - Mark III", "gamegear": "Sega - Game Gear", "sg-1000": "Sega - SG-1000", "sega32x": "Sega - 32X",
	"segacd": "Sega - Mega-CD - Sega CD", "dreamcast": "Sega - Dreamcast", "psx": "Sony - PlayStation", "psp": "Sony - PlayStation Portable",
	"pcengine": "NEC - PC Engine - TurboGrafx 16", "tg16": "NEC - PC Engine - TurboGrafx 16", "sgfx": "NEC - PC Engine SuperGrafx",
	"neocd": "SNK - Neo Geo CD", "ngp": "SNK - Neo Geo Pocket", "ngpc": "SNK - Neo Geo Pocket Color", "3do": "The 3DO Company - 3DO",
	"atari2600": "Atari - 2600", "atari5200": "Atari - 5200", "atari7800": "Atari - 7800", "atarilynx": "Atari - Lynx", "atarist": "Atari - ST",
	"amiga": "Commodore - Amiga", "c64": "Commodore - 64", "amstradcpc": "Amstrad - CPC", "zxspectrum": "Sinclair - ZX Spectrum",
	"msx": "Microsoft - MSX", "msx2": "Microsoft - MSX2", "coleco": "Coleco - ColecoVision", "intellivision": "Mattel - Intellivision",
	"odyssey": "Magnavox - Odyssey2", "vectrex": "GCE - Vectrex",
}

var artSem = make(chan struct{}, 4)

// artClient keeps a connection open for each of the four downloads that run at once. The default
// keeps two to a server and closes the rest, so half of them were set up again for every cover.
var artClient = &http.Client{Timeout: 10 * time.Second, Transport: func() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = cap(artSem)
	return t
}()}
var thumbBad = strings.NewReplacer("&", "_", "*", "_", "/", "_", ":", "_", "`", "_", "<", "_", ">", "_", "?", "_", "\\", "_", "|", "_")

func (a *App) artWanted(g *Game) bool {
	a.stMu.Lock()
	art := a.st.Art
	a.stMu.Unlock()
	return g.Image == "" && art && (thumbSys[g.Sys] != "" || g.Sys == "steam")
}

var (
	thumbBase = "https://raw.githubusercontent.com/libretro-thumbnails/" // thumbnails.libretro.com now answers 404 for every cover
	steamBase = "https://cdn.cloudflare.steamstatic.com/steam/apps/"
)

// artMissFor is how long a cover the server does not have is left alone before asking again.
const artMissFor = 24 * time.Hour

// artCache is where a game's downloaded cover lives, and the addresses to try for it in order.
// Covers are kept by game id, so two ROMs with the same file name in different folders get their own.
func (a *App) artCache(g *Game) (string, []string) {
	if g.Sys == "steam" { // Steam's own storefront picture for an app it has not cached locally
		id := g.Path[strings.LastIndex(g.Path, "/")+1:]
		return a.p("data", "art", "steam", id+".jpg"), []string{steamBase + url.PathEscape(id) + "/header.jpg"}
	}
	name := stem(g.Path)
	names := []string{name}
	if !strings.Contains(name, "(") { // no region in the file name: try the names libretro uses
		title := g.Title
		if title == "" {
			title = name
		}
		for _, region := range []string{"USA", "World", "Europe"} {
			names = append(names, title+" ("+region+")")
		}
	}
	var urls []string
	for _, n := range names {
		urls = append(urls, thumbBase+url.PathEscape(strings.ReplaceAll(thumbSys[g.Sys], " ", "_"))+"/master/Named_Boxarts/"+url.PathEscape(thumbBad.Replace(n))+".png")
	}
	return a.coverFile(g), urls
}

// fetchArt returns a cached box-art file for the game, downloading it once. "" when there is none.
// Only a cover the server answered 404 for every name is marked missing, and only for a day;
// being offline, rate limited or a server error just tries again next time.
//
// ctx is the request the cover is wanted for. The page asks for a cover per tile and drops the
// request when the tile scrolls away; without ctx every one of those still waited its turn and
// then asked GitHub up to four times, while the page's few connections to Jollycade sat behind them.
func (a *App) fetchArt(ctx context.Context, g *Game) string {
	p, urls := a.artCache(g)
	if exists(p) {
		return p
	}
	missing := func() bool {
		st, err := os.Stat(p + ".none")
		return err == nil && time.Since(st.ModTime()) < artMissFor
	}
	if missing() {
		return ""
	}
	select {
	case artSem <- struct{}{}:
	case <-ctx.Done():
		return ""
	}
	defer func() { <-artSem }()
	if exists(p) { // fetched while this one waited its turn
		return p
	}
	if missing() { // or found to be missing
		return ""
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	for _, u := range urls {
		b, status, err := getArt(ctx, artClient, u)
		if status == 404 {
			continue
		}
		if err != nil {
			if ctx.Err() == nil { // not wanted any more is no fault
				logf("art: %s: %v", g.Title, err)
			}
			return "" // try again another time
		}
		if os.WriteFile(p+".part", b, 0o644) != nil || os.Rename(p+".part", p) != nil {
			return ""
		}
		os.Remove(p + ".none")
		return p
	}
	os.WriteFile(p+".none", nil, 0o644)
	return ""
}

// getArt downloads one picture. A page that is not an image (an HTML error page, say) is an error.
func getArt(ctx context.Context, cl *http.Client, u string) ([]byte, int, error) {
	return getArtMax(ctx, cl, u, 8<<20)
}

// errArtTooBig: the picture is larger than the download allows. Up to 2.7.0 such a
// picture was cut off at the limit without a word and then failed to open, every run.
var errArtTooBig = errors.New("picture too big to download")

var errNotPicture = errors.New("not a picture")

// getArtMax downloads one picture of at most max bytes.
func getArtMax(ctx context.Context, cl *http.Client, u string, max int64) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "Jollycade/"+version)
	resp, err := cl.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "image/") && !strings.HasPrefix(ct, "application/octet-stream") {
		return nil, 200, fmt.Errorf("%w (%s)", errNotPicture, ct)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, 200, err
	}
	if int64(len(b)) > max {
		return nil, 200, errArtTooBig
	}
	if len(b) < 100 || !strings.HasPrefix(http.DetectContentType(b), "image/") {
		return nil, 200, errNotPicture
	}
	return b, 200, nil
}

// ---------- tools for machines that are not Polycades ----------

// Emulator bundles can contain thousands of assets and several large binaries.
const emulatorZIPLimit = 4 << 30

func unzip(archive, dir string) error {
	return unzipLimited(archive, dir, emulatorZIPLimit)
}

func unzipLimited(archive, dir string, limit int64) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	// Check the whole archive before overwriting any part of an installed emulator.
	// Subtract from the budget so even a ZIP64 size cannot overflow the sum.
	left := limit
	for _, f := range zr.File {
		if !f.Mode().IsRegular() {
			continue
		}
		if f.UncompressedSize64 > uint64(left) {
			return fmt.Errorf("ZIP exceeds the extraction limit of %d bytes", limit)
		}
		left -= int64(f.UncompressedSize64)
	}
	for _, f := range zr.File {
		if mode := f.Mode(); mode&os.ModeSymlink != 0 || (!mode.IsRegular() && !mode.IsDir()) {
			continue
		}
		dst := filepath.Join(dir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(dst, filepath.Clean(dir)+string(os.PathSeparator)) {
			continue
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := extractZIPFile(f, dst); err != nil {
			return err
		}
	}
	return nil
}

// Copy only an entry whose declared size has already been budgeted. Read
// through EOF for the ZIP checksum, even when it uses the last allowed byte.
func extractZIPFile(f *zip.File, dst string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	size := int64(f.UncompressedSize64)
	n, err := io.Copy(out, io.LimitReader(rc, size+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil && n != size {
		err = fmt.Errorf("unexpected size for %q in ZIP", f.Name)
	}
	return err
}

// sevenZip finds 7-Zip, or fetches the small official standalone extractor when it is not installed.
func (a *App) sevenZip() (string, error) {
	for _, p := range []string{`C:\Program Files\7-Zip\7z.exe`, `C:\Program Files (x86)\7-Zip\7z.exe`, a.p("data", "tools", "7zr.exe")} {
		if exists(p) {
			return p, nil
		}
	}
	p := a.p("data", "tools", "7zr.exe")
	if err := downloadFile("https://www.7-zip.org/a/7zr.exe", p, nil); err != nil {
		return "", fmt.Errorf("no 7-Zip available: %v", err)
	}
	return p, nil
}

type ghRelease struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func ghReleases(repo string) ([]ghRelease, error) {
	return releasesAt("https://api.github.com/repos/"+repo+"/releases?per_page=10", repo)
}

// ghLatest is a repository's newest release that is not marked a pre-release.
func ghLatest(repo string) (r ghRelease, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/"+repo+"/releases/latest", nil)
	req.Header.Set("User-Agent", "Jollycade/"+version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return r, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return r, fmt.Errorf("latest release of %s: HTTP %d", repo, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return r, fmt.Errorf("latest release of %s: %v", repo, err)
	}
	return r, nil
}

// releasesAt reads a release list in GitHub's shape, which Forgejo servers answer in too.
func releasesAt(api, repo string) ([]ghRelease, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second) // a small list; without a limit a silent server holds the install forever
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", api, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Jollycade/"+version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("releases for %s: HTTP %d", repo, resp.StatusCode)
	}
	var rels []ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rels); err != nil {
		return nil, fmt.Errorf("releases for %s: %v", repo, err)
	}
	return rels, nil
}

var reMameAsset = regexp.MustCompile(`^mame[0-9]+b_(64bit|x64)\.exe$`)

// installMAME downloads official MAME when there is none (cabinets without a Polycade install to copy from).
func (a *App) installMAME() error {
	if exists(a.mameExe()) {
		return nil
	}
	rels, err := ghReleases("mamedev/mame")
	if err != nil {
		return err
	}
	var lastErr error
	for _, r := range rels {
		for _, as := range r.Assets {
			if !reMameAsset.MatchString(strings.ToLower(as.Name)) {
				continue
			}
			a.status("Downloading MAME " + r.Tag + "…")
			arc, err := a.dlPath(as.Name)
			if err != nil {
				lastErr = err
				continue
			}
			if err := downloadFile(as.URL, arc, func(d, t int64) {
				a.emit("cores", map[string]any{"msg": fmt.Sprintf("Downloading MAME (%d of %d MB)", d>>20, t>>20)})
			}); err != nil {
				logf("update: MAME %s: %v", as.Name, err)
				lastErr = err
				continue // try the next matching download
			}
			a.status("Unpacking MAME…")
			if err := a.extract(arc, a.cfg.MameDir); err != nil {
				logf("update: MAME %s: %v", as.Name, err)
				lastErr = err
				continue
			}
			if !exists(a.mameExe()) {
				lastErr = errors.New("mame.exe missing after unpacking " + as.Name)
				logf("update: %v", lastErr)
				continue
			}
			logf("update: MAME %s installed", r.Tag)
			return nil
		}
	}
	if lastErr != nil {
		return lastErr
	}
	return errors.New("no MAME download found on GitHub")
}
