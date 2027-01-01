package main

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestZIPBudgetAndLinks(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	add := func(name, body string, mode os.FileMode) {
		t.Helper()
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(mode)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	add("first", "1234", 0o644)
	add("link", "first", os.ModeSymlink|0o777)
	add("nested/", "", os.ModeDir|0o755)
	add("nested/second", "5678", 0o644)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	src, dst := filepath.Join(t.TempDir(), "files.zip"), t.TempDir()
	if err := os.WriteFile(src, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(dst, "first")
	if err := os.WriteFile(first, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := unzipLimited(src, dst, 7); err == nil {
		t.Fatal("two 4-byte files exceeded the 7-byte budget")
	}
	check := func(p, want string) {
		t.Helper()
		got, err := os.ReadFile(p)
		if err != nil || string(got) != want {
			t.Fatalf("%s: got %q, %v, want %q", p, got, err, want)
		}
	}
	check(first, "old")
	if err := unzipLimited(src, dst, 8); err != nil {
		t.Fatal(err)
	}
	check(first, "1234")
	check(filepath.Join(dst, "nested", "second"), "5678")
	if _, err := os.Lstat(filepath.Join(dst, "link")); !os.IsNotExist(err) {
		t.Fatalf("a symbolic link entry was extracted: %v", err)
	}
}

// Check the rules without ever invoking the real power, uninstall or device commands.
func TestAPIMethods(t *testing.T) {
	check := func(want bool, paths ...string) {
		t.Helper()
		for _, path := range paths {
			r := httptest.NewRequest("GET", "/api/"+path, nil)
			if postRequired(r.URL.Path, r) != want {
				t.Errorf("%s: want POST required = %v", path, want)
			}
		}
	}
	check(true, "quit", "power", "reset", "uninstall", "install", "upinstall", "update",
		"pref", "hardware?send=keyboard", "lights?on=1", "marquee?id=", "artpick?choose=0",
		"guide?save=0", "guide?remove=1", "whatsnew?seen=1", "findart?go=1", "findartkey",
		"upcheck?auto=0", "upcheck?told=3.5.1", "upcheck?check=1", "padpair", "cores/install",
		"prefetch", "saverpick", "marqpick", "session", "launch", "rescan", "open", "log",
		"fav", "beaten", "hide", "hidesys", "autostart", "setupdone", "roms", "artfolder",
		"assign", "lock", "unlock", "relock")
	check(false, "boot", "games?view=all", "events", "health", "upcheck", "findart", "lights",
		"whatsnew", "marquee", "artpick?id=g&pic=0&t=1", "hardware?ble=1", "browse?path=")
}

func TestLocalUI(t *testing.T) {
	a := kindApp(t)
	mux := http.NewServeMux()
	a.routes(mux, "/test")
	const addr = "127.0.0.1:48312"
	ui := localUI(addr, mux)
	request := func(method, path, host, origin string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, "/test/"+path, nil)
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		ui.ServeHTTP(w, r)
		if w.Code != want || (want == 405 && w.Header().Get("Allow") != "POST") {
			t.Fatalf("%s %s host %q origin %q: got %d, want %d", method, path, host, origin, w.Code, want)
		}
	}
	const pref = "api/pref?tileFill=1"
	for _, host := range []string{"", "localhost:48312", "127.0.0.1", "127.0.0.1:48313", "example.org:48312"} {
		request("GET", "app.js", host, "", 403)
		request("POST", pref, host, "", 403)
	}
	for _, method := range []string{"GET", "HEAD", "PUT", "DELETE", "OPTIONS"} {
		request(method, pref, addr, "", 405)
	}
	request("POST", pref, addr, "https://example.org", 403)
	request("GET", "api/upcheck?auto=0", addr, "", 405)
	if a.st.TileFill || a.st.NoUpdateCheck {
		t.Fatal("a refused command changed a setting")
	}
	request("GET", "api/upcheck", addr, "", 200)
	request("GET", "app.js", addr, "", 200)
	request("POST", pref, addr, "http://"+addr, 200)
	request("POST", "api/upcheck?auto=0", addr, "", 200)
	if !a.st.TileFill || !a.st.NoUpdateCheck {
		t.Fatal("the menu's own requests did not take effect")
	}
}

// A core download uses a single DLL from its ZIP. Ignore links, including one
// with the expected name, and leave the installed core alone on a failed update.
func TestCoreZIP(t *testing.T) {
	a := kindApp(t)
	a.cfg.RetroArchDir = a.p("retroarch")
	archive := func(includeDLL bool) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		h := &zip.FileHeader{Name: "demo_libretro.dll"}
		h.SetMode(os.ModeSymlink | 0o777)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("link target")); err != nil {
			t.Fatal(err)
		}
		if includeDLL {
			w, err = z.Create("bin/demo_libretro.dll")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte("test core")); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	install := func(b []byte) error {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write(b)
		}))
		defer srv.Close()
		a.cfg.CoreURL = srv.URL + "/"
		return a.installCore("demo")
	}
	if err := install(archive(true)); err != nil {
		t.Fatal(err)
	}
	if err := install(archive(false)); err == nil {
		t.Fatal("a link was installed as a core")
	}
	if b, err := os.ReadFile(a.corePath("demo")); err != nil || string(b) != "test core" {
		t.Fatalf("installed DLL: %q, %v", b, err)
	}
}
