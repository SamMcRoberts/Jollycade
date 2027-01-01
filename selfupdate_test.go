package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRelease serves a release folder: latest.json and one zip holding Jollycade/Jollycade.exe.
type fakeRelease struct {
	srv  *httptest.Server
	list updateInfo
	zip  []byte
	raw  string // when set, served as latest.json as it is
}

func newFakeRelease(t *testing.T, ver string, exe []byte) *fakeRelease {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string][]byte{"Jollycade/Jollycade.exe": exe, "Jollycade/README.txt": []byte("JOLLYCADE " + ver), "../escape.txt": []byte("no")} {
		w, _ := zw.Create(name)
		w.Write(body)
	}
	zw.Close()
	sum := sha256.Sum256(buf.Bytes())
	f := &fakeRelease{zip: buf.Bytes()}
	f.list = updateInfo{Version: ver, Zip: "Jollycade-" + ver + ".zip", SHA256: hex.EncodeToString(sum[:]), Size: int64(buf.Len()), Notes: []string{"A new thing"}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch filepath.Base(r.URL.Path) {
		case "latest.json":
			if f.raw != "" {
				w.Write([]byte(f.raw))
				return
			}
			json.NewEncoder(w).Encode(f.list)
		case f.list.Zip:
			w.Write(f.zip)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func fakeExe(mark string) []byte {
	b := make([]byte, 1<<20+64)
	rand.New(rand.NewSource(1)).Read(b) // noise, so the zip stays above the size a real download must have
	copy(b, "MZ"+mark)
	return b
}

func TestVerNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"2.2.0", "2.1.0", true}, {"2.10.0", "2.9.1", true}, {"2.1.0", "2.1.0", false}, {"2.1", "2.1.0", false}, {"2.1.1", "2.1", true}, {"1.9.9", "2.0.0", false}, {"3.0.0", "2.99.99", true}} {
		if got := verNewer(c.a, c.b); got != c.want {
			t.Errorf("verNewer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

func TestUpdateCheck(t *testing.T) {
	a := v2App(t)
	f := newFakeRelease(t, "99.0.0", fakeExe("new"))
	a.cfg.UpdateURL = f.srv.URL + "/release"
	events := make(chan string, 8)
	a.subs[events] = true

	in, err := a.checkUpdate()
	if err != nil || in == nil || in.Version != "99.0.0" {
		t.Fatalf("a newer version should be found: %+v %v", in, err)
	}
	if st := a.updateState(); st["version"] != "99.0.0" || st["checked"].(int64) == 0 {
		t.Fatalf("state: %v", st)
	}
	select {
	case e := <-events:
		if !strings.Contains(e, `"update"`) || !strings.Contains(e, "99.0.0") {
			t.Fatalf("event: %s", e)
		}
	default:
		t.Fatal("the menu was not told")
	}
	a.checkUpdate()
	select {
	case e := <-events:
		t.Fatalf("told twice about the same version: %s", e)
	default:
	}

	f.list.Version = version // nothing newer
	if in, err := a.checkUpdate(); in != nil || err != nil || a.updateState()["version"] != nil {
		t.Fatalf("the running version is current: %+v %v", in, err)
	}

	// a list that could point the download somewhere else, or is malformed, is refused whole
	good := f.list
	good.Version = "99.0.0"
	for name, bad := range map[string]func(*updateInfo){
		"path in zip":   func(u *updateInfo) { u.Zip = "../Jollycade-99.0.0.zip" },
		"address":       func(u *updateInfo) { u.Zip = "https://example.com/Jollycade-99.0.0.zip" },
		"other file":    func(u *updateInfo) { u.Zip = "setup.exe" },
		"short sum":     func(u *updateInfo) { u.SHA256 = "abc123" },
		"no size":       func(u *updateInfo) { u.Size = 0 },
		"odd version":   func(u *updateInfo) { u.Version = "99.0.0-beta; rm" },
		"empty version": func(u *updateInfo) { u.Version = "" },
	} {
		f.list = good
		bad(&f.list)
		if in, err := a.checkUpdate(); err == nil || in != nil {
			t.Errorf("%s: accepted", name)
		}
	}
	f.raw = "<html>not found</html>"
	if _, err := a.checkUpdate(); err == nil {
		t.Error("a page that is not the list was accepted")
	}
}

func TestUpdateInstall(t *testing.T) {
	t.Setenv("JOLLYCADE_FAKE_UPDATE", "1")
	a := v2App(t)
	f := newFakeRelease(t, "99.0.0", fakeExe("new"))
	a.cfg.UpdateURL = f.srv.URL + "/release/"
	exe := filepath.Join(a.dir, "Jollycade.exe")
	os.WriteFile(exe, []byte("MZold"), 0o755)
	started := ""
	oldSelf, oldRun := selfExe, relaunch
	selfExe, relaunch = func() (string, error) { return exe, nil }, func(p string) { started = p }
	t.Cleanup(func() { selfExe, relaunch = oldSelf, oldRun })
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b[:min(len(b), 5)]) }
	backups := func() []string { m, _ := filepath.Glob(a.p("backup", "versions", "*.exe")); return m }

	// a download that is not the published one changes nothing
	good := f.list.SHA256
	f.list.SHA256 = strings.Repeat("0", 64)
	if _, err := a.installUpdate(); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("wrong checksum: %v", err)
	}
	f.list.SHA256 = good
	f.list.Size++
	if _, err := a.installUpdate(); err == nil {
		t.Fatal("wrong size accepted")
	}
	f.list.Size--
	if read(exe) != "MZold" || started != "" || len(backups()) != 0 {
		t.Fatal("a refused download must leave everything as it was")
	}

	// a zip without a real program in it
	junk := newFakeRelease(t, "99.0.0", fakeExe("no")[:200000]) // too small to be the program
	a.cfg.UpdateURL = junk.srv.URL
	if _, err := a.installUpdate(); err == nil {
		t.Fatal("a zip with no usable exe was installed")
	}
	a.cfg.UpdateURL = f.srv.URL + "/release/"
	if read(exe) != "MZold" || len(backups()) != 0 {
		t.Fatal("a bad zip must leave everything as it was")
	}

	// not while a game runs
	a.sess = &Session{}
	if _, err := a.installUpdate(); err == nil {
		t.Fatal("updated under a running game")
	}
	a.sess = nil

	// the real thing
	ver, err := a.installUpdate()
	if err != nil || ver != "99.0.0" {
		t.Fatalf("install: %q %v", ver, err)
	}
	if read(exe) != "MZnew" || started != exe {
		t.Fatalf("new exe not in place or not started: %q %q", read(exe), started)
	}
	if b := backups(); len(b) != 1 || read(b[0]) != "MZold" || !strings.Contains(filepath.Base(b[0]), "Jollycade-"+version+"-") {
		t.Fatalf("the old exe should be kept in backup\\versions: %v", b)
	}
	if read(filepath.Join(a.dir, "README.txt")) != "JOLLY" {
		t.Fatal("the new README was not copied")
	}
	if exists(filepath.Join(a.dir, "data", "escape.txt")) || exists(filepath.Join(a.dir, "data", "update", "escape.txt")) {
		t.Fatal("a zip entry escaped the update folder")
	}
	if a.st.UpdatedFrom != version {
		t.Fatalf("updatedFrom: %q", a.st.UpdatedFrom)
	}

	// already the newest
	f.list.Version = version
	if _, err := a.installUpdate(); err == nil {
		t.Fatal("installed a version that is not newer")
	}
}

func TestUpdateRoutes(t *testing.T) {
	a := v2App(t)
	f := newFakeRelease(t, "99.0.0", fakeExe("new"))
	a.cfg.UpdateURL = f.srv.URL
	mux := http.NewServeMux()
	a.routes(mux, "/t")
	srv := httptest.NewServer(mux)
	defer srv.Close()
	request := func(method, q string) map[string]any {
		req, err := http.NewRequest(method, srv.URL+"/t/api/"+q, nil)
		if err != nil {
			t.Fatal(err)
		}
		r, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		return m
	}
	up := func(m map[string]any) map[string]any { return m["update"].(map[string]any) }
	if u := up(request("GET", "upcheck")); u["auto"] != true || u["version"] != nil {
		t.Fatalf("before any check: %v", u)
	}
	if u := up(request("POST", "upcheck?check=1")); u["version"] != "99.0.0" || u["told"] != "" {
		t.Fatalf("check now: %v", u)
	}
	if u := up(request("POST", "upcheck?told=99.0.0&auto=0")); u["told"] != "99.0.0" || u["auto"] != false || !a.st.NoUpdateCheck {
		t.Fatalf("told and off: %v", u)
	}
	if u := a.boot()["update"].(map[string]any); u["version"] != "99.0.0" {
		t.Fatalf("boot: %v", u)
	}
	a.st.Lock = "udlr" // installing is behind the lock, like the other updates
	if m := request("POST", "upinstall"); m["locked"] != true {
		t.Fatalf("install while locked: %v", m)
	}
	f.srv.Close()
	if m := request("POST", "upcheck?check=1"); m["ok"] != false || m["error"] == nil {
		t.Fatalf("no network: %v", m)
	}
}

// After an update only the exe that was just replaced stays in backup\versions. Anything that
// is not one of the updater's own files is left alone.
func TestPruneOldExes(t *testing.T) {
	a := v2App(t)
	dir := a.p("backup", "versions")
	os.MkdirAll(filepath.Join(dir, "Jollycade-1.0.0-20250101-000000.exe.d"), 0o755)
	names := []string{
		"Jollycade-2.0.0-20261223-161600.exe",
		"Jollycade-2.2.0-20261223-162732.exe",
		"Jollycade-2.10.0-20270102-090000.exe",
		"Jollycade-2.3.0-20261223-184049.exe",
		"notes.txt",
		"Jollycade-mine.exe",
		"Jollycade-2.3.0-20261223-184049.exe.bak",
	}
	for _, n := range names {
		os.WriteFile(filepath.Join(dir, n), []byte("MZ"), 0o644)
	}
	a.pruneOldExes(1)
	want := map[string]bool{"Jollycade-2.10.0-20270102-090000.exe": true, "notes.txt": true, "Jollycade-mine.exe": true,
		"Jollycade-2.3.0-20261223-184049.exe.bak": true, "Jollycade-1.0.0-20250101-000000.exe.d": true}
	ents, _ := os.ReadDir(dir)
	if len(ents) != len(want) {
		t.Errorf("%d entries left, want %d", len(ents), len(want))
	}
	for _, e := range ents {
		if !want[e.Name()] {
			t.Errorf("%s should have been removed", e.Name())
		}
	}
	a.pruneOldExes(1) // nothing more to do
	if ents2, _ := os.ReadDir(dir); len(ents2) != len(want) {
		t.Errorf("a second run changed the folder")
	}
}
