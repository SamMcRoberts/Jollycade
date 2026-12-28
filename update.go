package main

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
	"regexp"
	"strings"
	"time"
)

func (a *App) saveConfig() {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	a.saveConfigLocked()
}

// saveConfigLocked writes config.json. The caller holds cfgMu.
func (a *App) saveConfigLocked() {
	b, _ := json.MarshalIndent(a.cfg, "", "  ")
	if err := writeFileSync(a.p("config.json"), b, 0o644); err != nil {
		logf("config: cannot save: %v", err)
	}
}

func (a *App) status(msg string) {
	logf("update: %s", msg)
	a.emit("cores", map[string]any{"msg": msg})
}

// downloadIdle is how long a download may go without a single byte arriving before it is given
// up. It is not a limit on the whole download: a slow line that keeps sending is left to finish.
var downloadIdle = 60 * time.Second // shortened in tests

func downloadFile(url, dst string, progress func(done, total int64)) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	idle := time.AfterFunc(downloadIdle, cancel) // also covers the wait for the server's first answer
	defer idle.Stop()
	stalled := func(err error) error {
		if ctx.Err() != nil {
			return fmt.Errorf("%s: the download stopped (nothing arrived for %s)", url, downloadIdle)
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
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	os.MkdirAll(filepath.Dir(dst), 0o755)
	out, err := os.Create(dst + ".part")
	if err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	var done int64
	last := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			idle.Reset(downloadIdle)
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				return werr
			}
			done += int64(n)
			if progress != nil && time.Since(last) > time.Second {
				last = time.Now()
				progress(done, resp.ContentLength)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			return stalled(rerr)
		}
	}
	if done < 100000 {
		out.Close()
		return fmt.Errorf("%s: download too small (%d bytes)", url, done)
	}
	// flushed before it gets its real name: a download that is kept and reused (RetroArch's archive)
	// must not be left looking finished and holding nothing after a power cut
	err = out.Sync()
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(dst+".part", dst)
}

func (a *App) extract(archive, dir string) error {
	if strings.HasSuffix(strings.ToLower(archive), ".zip") {
		return unzip(archive, dir)
	}
	seven, err := a.sevenZip()
	if err != nil {
		return err
	}
	os.MkdirAll(dir, 0o755)
	cmd := exec.Command(seven, "x", archive, "-o"+dir, "-y")
	procAttr(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("7z: %v: %s", err, tailBytes(out, 300))
	}
	return nil
}

func tailBytes(b []byte, n int) string {
	if len(b) > n {
		b = b[len(b)-n:]
	}
	return string(b)
}

func findFile(root, name string, prefer string) string {
	best := ""
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.EqualFold(info.Name(), name) {
			if best == "" || (prefer != "" && strings.Contains(strings.ToLower(p), prefer) && !strings.Contains(strings.ToLower(best), prefer)) {
				best = p
			}
			if prefer == "" || strings.Contains(strings.ToLower(best), prefer) {
				return filepath.SkipAll // nothing further on can be a better match
			}
		}
		return nil
	})
	return best
}

func copyTree(src, dst string, overwrite bool) {
	filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		d := filepath.Join(dst, rel)
		if info.IsDir() {
			os.MkdirAll(d, 0o755)
			return nil
		}
		if !overwrite && exists(d) {
			return nil
		}
		copyFile(p, d)
		return nil
	})
}

// moveTree puts the folder src at dst. When dst is not there yet it is one rename, which on the
// same disk takes no time and no extra space; RetroArch unpacked is some ten thousand files, and
// copying them took a minute or more and left a second copy behind. Otherwise, and whenever the
// rename is refused, it is copied as before.
func moveTree(src, dst string) {
	if !exists(dst) && os.MkdirAll(filepath.Dir(dst), 0o755) == nil && os.Rename(src, dst) == nil {
		return
	}
	copyTree(src, dst, true)
}

var reRAVer = regexp.MustCompile(`/stable/([0-9.]+)/`)

// updateRetroArch installs the configured RetroArch build beside the old one, carries over
// cores, BIOS folder and settings, then switches to it. The old folder is left untouched.
func (a *App) updateRetroArch() error {
	url := a.cfg.RetroArchURL
	ver := "new"
	if m := reRAVer.FindStringSubmatch(url); m != nil {
		ver = m[1]
	}
	newDir := a.p("emulators", "retroarch-"+ver)
	if strings.EqualFold(a.retroArchDir(), newDir) && exists(filepath.Join(newDir, "retroarch.exe")) {
		return nil
	}
	arc := a.p("data", "dl", "RetroArch-"+ver+".7z")
	if !exists(arc) {
		err := downloadFile(url, arc, func(d, t int64) {
			a.emit("cores", map[string]any{"msg": fmt.Sprintf("Downloading RetroArch %s (%d of %d MB)", ver, d>>20, t>>20)})
		})
		if err != nil {
			return err
		}
	}
	a.status("Unpacking RetroArch " + ver + "…")
	tmp := a.p("data", "dl", "ra-"+ver)
	if err := a.extract(arc, tmp); err != nil {
		return err
	}
	exe := findFile(tmp, "retroarch.exe", "")
	if exe == "" {
		return errors.New("retroarch.exe not found in the download")
	}
	a.status("Installing RetroArch " + ver + "…")
	moveTree(filepath.Dir(exe), newDir)
	old := a.retroArchDir()
	for _, d := range []string{"cores", "system", "config"} {
		copyTree(filepath.Join(old, d), filepath.Join(newDir, d), true)
	}
	for _, d := range []string{"shaders", "overlays", "autoconfig"} {
		copyTree(filepath.Join(old, d), filepath.Join(newDir, d), false)
	}
	copyFile(filepath.Join(old, "retroarch.cfg"), filepath.Join(newDir, "retroarch.cfg"))
	copyFile(filepath.Join(old, "retroarch-core-options.cfg"), filepath.Join(newDir, "retroarch-core-options.cfg"))
	if !exists(filepath.Join(newDir, "retroarch.exe")) {
		return errors.New("install failed: retroarch.exe missing in " + newDir)
	}
	a.setRetroArchDir(newDir)
	logf("update: RetroArch %s active in %s (previous kept in %s)", ver, newDir, old)
	return nil
}

func (a *App) installOpenBOR() error {
	if exists(a.openBORExe()) {
		return nil
	}
	rels, err := ghReleases("DCurrent/openbor")
	if err != nil {
		return err
	}
	var lastErr error
	for _, r := range rels {
		for _, as := range r.Assets {
			n := strings.ToLower(as.Name)
			if !(strings.HasSuffix(n, ".7z") || strings.HasSuffix(n, ".zip")) {
				continue
			}
			a.status("Downloading OpenBOR " + r.Tag + "…")
			arc, err := a.dlPath(as.Name)
			if err != nil {
				lastErr = err
				continue
			}
			if err := downloadFile(as.URL, arc, nil); err != nil {
				logf("update: OpenBOR %s: %v", as.Name, err)
				lastErr = err
				continue // try the next matching download
			}
			dir := a.p("emulators", "openbor")
			if err := a.extract(arc, dir); err != nil {
				logf("update: OpenBOR %s: %v", as.Name, err)
				lastErr = err
				continue
			}
			exe := findFile(dir, "OpenBOR.exe", "win")
			if exe == "" {
				lastErr = errors.New("OpenBOR.exe not found in " + as.Name)
				logf("update: %v", lastErr)
				continue
			}
			a.setOpenBORExe(exe)
			logf("update: OpenBOR %s installed at %s", r.Tag, exe)
			return nil
		}
	}
	if lastErr != nil {
		return lastErr
	}
	return errors.New("no OpenBOR download found on GitHub")
}

// updateEverything: RetroArch, then missing cores, then OpenBOR. Runs only when asked from Settings.
func (a *App) updateEverything() {
	var problems []string
	a.status("Downloading RetroArch…")
	if err := a.updateRetroArch(); err != nil {
		logf("update: RetroArch failed: %v", err)
		problems = append(problems, "RetroArch: "+err.Error())
	}
	if err := a.installMAME(); err != nil {
		logf("update: MAME failed: %v", err)
		problems = append(problems, "MAME: "+err.Error())
	}
	ok, want := a.installCores()
	if ok < want {
		problems = append(problems, fmt.Sprintf("cores: %d of %d installed", ok, want))
	}
	if err := a.installOpenBOR(); err != nil {
		logf("update: OpenBOR failed: %v", err)
		problems = append(problems, "OpenBOR: "+err.Error())
	}
	problems = append(problems, a.installStandalones()...)
	if err := a.installShaders(); err != nil {
		logf("update: shaders failed: %v", err)
		problems = append(problems, "CRT shaders: "+err.Error())
	}
	logf("update: finished, problems: %v", problems)
	a.emit("cores", map[string]any{"msg": "", "done": true, "installed": ok, "wanted": want, "problems": problems})
}
