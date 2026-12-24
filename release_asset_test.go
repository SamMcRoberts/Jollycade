package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

// toServer sends every request (api.github.com, release downloads) to a local test server.
type toServer struct{ u *url.URL }

func (t toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = t.u.Scheme, t.u.Host
	return http.DefaultTransport.RoundTrip(r)
}

func zipWith(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(body)
	}
	zw.Close()
	return buf.Bytes()
}

// fakeOpenBORReleases serves a GitHub release list for DCurrent/openbor and the given downloads.
// A name with no body answers 404.
func fakeOpenBORReleases(t *testing.T, rels []ghRelease, files map[string][]byte) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/DCurrent/openbor/releases" {
			json.NewEncoder(w).Encode(rels)
			return
		}
		if b, ok := files[filepath.Base(r.URL.Path)]; ok && b != nil {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = toServer{u}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
}

func release(tag string, names ...string) ghRelease {
	r := ghRelease{Tag: tag}
	for _, n := range names {
		r.Assets = append(r.Assets, struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		}{n, "https://github.com/DCurrent/openbor/releases/download/" + tag + "/" + n})
	}
	return r
}

func TestInstallOpenBORTriesNextAsset(t *testing.T) {
	filler := fakeExe("filler") // big enough to pass the download size check
	fakeOpenBORReleases(t,
		[]ghRelease{
			release("v4", "missing.zip", "corrupt.zip", "noexe.zip", "source.tar.gz"),
			release("v3", "good.zip"),
		},
		map[string][]byte{
			"missing.zip": nil,
			"corrupt.zip": filler,
			"noexe.zip":   zipWith(t, map[string][]byte{"README.bin": filler}),
			"good.zip":    zipWith(t, map[string][]byte{"OpenBOR/win/OpenBOR.exe": filler}),
		})
	a := &App{dir: t.TempDir(), subs: map[chan string]bool{}}
	if err := a.installOpenBOR(); err != nil {
		t.Fatalf("install: %v", err)
	}
	want := a.p("emulators", "openbor", "OpenBOR", "win", "OpenBOR.exe")
	if a.cfg.OpenBORExe != want {
		t.Fatalf("OpenBORExe = %q, want %q", a.cfg.OpenBORExe, want)
	}
}

func TestInstallOpenBORReportsLastFailure(t *testing.T) {
	filler := fakeExe("filler")
	fakeOpenBORReleases(t,
		[]ghRelease{release("v4", "missing.zip", "noexe.zip")},
		map[string][]byte{
			"missing.zip": nil,
			"noexe.zip":   zipWith(t, map[string][]byte{"README.bin": filler}),
		})
	a := &App{dir: t.TempDir(), subs: map[chan string]bool{}}
	err := a.installOpenBOR()
	if err == nil || !strings.Contains(err.Error(), "OpenBOR.exe not found in noexe.zip") {
		t.Fatalf("want the last asset's failure, got %v", err)
	}
	if a.cfg.OpenBORExe != "" {
		t.Fatalf("OpenBORExe set to %q after a failed install", a.cfg.OpenBORExe)
	}
}
