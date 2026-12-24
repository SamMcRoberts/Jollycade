package main

// Regression tests for things that broke once and are easy to break again without noticing.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// nullsIn lists where a JSON answer holds null.
func nullsIn(v any, at string, out *[]string) {
	switch x := v.(type) {
	case nil:
		*out = append(*out, at)
	case map[string]any:
		for k, c := range x {
			nullsIn(c, at+"."+k, out)
		}
	case []any:
		for i, c := range x {
			if i > 2 { // the first few rows show the shape
				break
			}
			nullsIn(c, at+"[]", out)
		}
	}
}

// The page reads lists with .length, [0] and .map, and throws on null. Go sends an empty
// list that was never filled in as null, so a fresh install (no ROM folder, no games, no
// state) is where that shows: 2.4.0 broke first-run setup this way (#31). Every answer the
// page gets at start and in Settings is checked, on a fresh install and with a library.
func TestAnswersHoldNoUnexpectedNulls(t *testing.T) {
	// null is right here: nothing is running, nothing was found
	allowed := map[string]bool{"boot.session": true, "game.plays": true, "upcheck.update.notes": true}
	check := func(name string, a *App, paths []string) {
		mux := http.NewServeMux()
		a.routes(mux, "/t")
		srv := httptest.NewServer(mux)
		defer srv.Close()
		for _, p := range paths {
			resp, err := http.Get(srv.URL + "/t/api/" + p)
			if err != nil {
				t.Fatal(err)
			}
			var v any
			err = json.NewDecoder(resp.Body).Decode(&v)
			resp.Body.Close()
			if err != nil {
				t.Errorf("%s: %s is not JSON: %v", name, p, err)
				continue
			}
			var nulls []string
			nullsIn(v, strings.SplitN(p, "?", 2)[0], &nulls)
			sort.Strings(nulls)
			for _, n := range nulls {
				if !allowed[n] {
					t.Errorf("%s: %s is null in the answer to api/%s. The page will read it as a list or a value; send an empty one.", name, n, p)
				}
			}
		}
	}
	start := []string{"boot", "health", "games?view=all", "games?q=zz+no+such+game", "games?q=a&count=1", "games?view=systems", "games?view=fav", "games?view=recent", "collections", "extras", "savers", "marquees", "saver", "tune", "upcheck", "whatsnew", "pads", "marquee", "browse?path="}

	fresh, _ := uiApp(t)
	check("fresh install", fresh, start)

	full, _ := uiApp(t)
	withLibrary(t, full)
	id := full.games[0].ID
	check("with a library", full, append(start, "game?id="+id, "games?sys=nes", "browse?path="+filepath.Dir(full.dir)))
}

// What Jollycade hands to the emulators. Each of these was a bug on a cabinet:
//   - the CRT shader goes as two arguments; RetroArch 1.8.5 rejects --set-shader=PATH (#4)
//   - RetroArch's quit key is unset, so an Exit button that also sends Escape cannot quit the game (#28)
//   - a core with an override file gets one complete settings file through --config (#9)
//   - MAME is told where the game's bezel is (#10)
func TestLaunchArguments(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in emulators are shell scripts")
	}
	a, _ := uiApp(t)
	withLibrary(t, a)
	script := func(p string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	touch := func(p string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	ra := a.cfg.RetroArchDir
	script(a.raExe())
	touch(a.corePath("nestopia"))
	shader := filepath.Join(ra, "shaders", "shaders_slang", filepath.FromSlash(crtPresets["light"][0])+".slangp")
	touch(shader)
	os.WriteFile(filepath.Join(ra, "retroarch.cfg"), []byte("video_driver = \"vulkan\"\ninput_exit_emulator = \"escape\"\n"), 0o644)
	a.st.CRT = "light"

	var nes *Game
	for _, g := range a.games {
		if g.Title == "Alpha" {
			nes = g
		}
	}
	run := func(g *Game) []string {
		t.Helper()
		if err := a.launch(g.ID, "fresh"); err != nil {
			t.Fatal(err)
		}
		s := a.session()
		args := append([]string(nil), s.cmd.Args...)
		s.cmd.Process.Kill()
		select {
		case <-s.done:
		case <-time.After(10 * time.Second):
			t.Fatal("the stand-in emulator did not end")
		}
		for end := time.Now().Add(2 * time.Second); a.session() != nil && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		}
		return args
	}
	has := func(args []string, want ...string) bool {
		for i := 0; i+len(want) <= len(args); i++ {
			if fmt.Sprint(args[i:i+len(want)]) == fmt.Sprint(want) {
				return true
			}
		}
		return false
	}

	args := run(nes)
	if !has(args, "--set-shader", shader) {
		t.Errorf("the shader must be its own argument after --set-shader: %q", args)
	}
	for _, x := range args {
		if strings.HasPrefix(x, "--set-shader=") {
			t.Errorf("RetroArch 1.8.5 rejects %q", x)
		}
	}
	ov := a.p("data", "retroarch-override.cfg")
	if !has(args, "--appendconfig", ov) {
		t.Errorf("without an override file the short settings file is appended: %q", args)
	}
	b, _ := os.ReadFile(ov)
	for _, want := range []string{`input_exit_emulator = "nul"`, `network_cmd_enable = "true"`, `savestate_auto_save = "true"`, `video_fullscreen = "true"`} {
		if !strings.Contains(string(b), want+"\n") {
			t.Errorf("the settings handed to RetroArch lack %s:\n%s", want, b)
		}
	}

	// a core override file: RetroArch before 1.15 would drop --appendconfig
	touch(filepath.Join(ra, "config", coreFolder["nestopia"], coreFolder["nestopia"]+".cfg"))
	args = run(nes)
	full := a.p("data", "retroarch-run.cfg")
	if !has(args, "--config", full) || has(args, "--appendconfig", ov) {
		t.Errorf("with an override file RetroArch gets one complete settings file: %q", args)
	}
	b, _ = os.ReadFile(full)
	if strings.Count(string(b), "input_exit_emulator") != 1 || !strings.Contains(string(b), `input_exit_emulator = "nul"`) || !strings.Contains(string(b), `video_driver = "vulkan"`) {
		t.Errorf("the complete settings file should keep RetroArch's own settings and replace ours:\n%s", b)
	}

	// MAME and the bezel Polycade keeps beside its emulators folder
	script(a.mameExe())
	arcade := filepath.Join(a.cfg.RomRoots[0], "arcade", "dkong.zip")
	touch(arcade)
	poly := filepath.Join(filepath.Dir(a.dir), "polycade")
	touch(filepath.Join(poly, "dkong.zip"))
	a.cfg.ImportFrom = filepath.Join(poly, "emulators")
	games, unk := a.scanRoots(a.cfg.RomRoots, nil)
	a.setGames(games, unk)
	var dk *Game
	for _, g := range games {
		if filepath.Base(g.Path) == "dkong.zip" {
			dk = g
		}
	}
	if dk == nil {
		t.Fatal("the arcade game was not found")
	}
	args = run(dk)
	if !has(args, "dkong", "-rompath", filepath.Dir(arcade)) || !has(args, "-artpath", poly+";artwork") {
		t.Errorf("MAME arguments: %q", args)
	}
}

// While Polycade's emulators are being copied on first start, their systems say so
// and are not reported as broken (#16). One waiting its turn counts too.
func TestCopyingIsNotBroken(t *testing.T) {
	a, _ := uiApp(t)
	withLibrary(t, a)
	nes := systemByID["nes"]
	if _, err := a.emuFor(nes); err == nil || strings.Contains(err.Error(), "copied") {
		t.Fatalf("with no copy running, a missing RetroArch is missing: %v", err)
	}
	a.setImporting("RetroArch", true)
	a.setImporting("MAME", true)
	_, err := a.emuFor(nes)
	if _, ok := err.(errCopying); !ok {
		t.Fatalf("during the copy: %v", err)
	}
	if _, err := a.emuFor(systemByID["mame"]); err == nil || !strings.Contains(err.Error(), "copied") {
		t.Fatalf("MAME waiting its turn: %v", err)
	}
	rows := a.health()["systems"].([]map[string]any)
	if len(rows) == 0 {
		t.Fatal("no systems in health")
	}
	for _, r := range rows {
		if r["id"] == "nes" && (r["copying"] != true || r["ok"] != false || len(r["bios"].([]string)) != 0) {
			t.Fatalf("health row during the copy: %v", r)
		}
	}
	a.setImporting("RetroArch", false)
	if _, err := a.emuFor(nes); err == nil || strings.Contains(err.Error(), "copied") {
		t.Fatalf("after the copy a missing RetroArch is missing again: %v", err)
	}
}

// docs/REGRESSIONS.md says which test guards each past fix. A test that is renamed or
// removed must not leave that list pointing at nothing.
func TestRegressionListNamesRealTests(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("docs", "REGRESSIONS.md"))
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob("*_test.go")
	var src strings.Builder
	for _, f := range files {
		b, _ := os.ReadFile(f)
		src.Write(b)
	}
	named := 0
	for _, w := range strings.FieldsFunc(string(doc), func(r rune) bool { return r == '`' || r == ' ' || r == ',' || r == '|' || r == '\n' }) {
		switch {
		case len(w) > 5 && strings.HasPrefix(w, "Test") && w[4] >= 'A' && w[4] <= 'Z': // a test's name, not the word
			named++
			if !strings.Contains(src.String(), "func "+w+"(") {
				t.Errorf("docs/REGRESSIONS.md names %s, which is not a test", w)
			}
		case strings.HasSuffix(w, "_test.go"):
			named++
			if !exists(w) {
				t.Errorf("docs/REGRESSIONS.md names %s, which is not a file", w)
			}
		}
	}
	if named < 30 {
		t.Fatalf("only %d tests named in docs/REGRESSIONS.md: was the list cut?", named)
	}
}
