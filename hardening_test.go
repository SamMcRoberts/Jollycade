package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A cabinet is switched off at the wall, and that can happen during an update. Up to 2.5.2 the
// running exe was moved aside and the new one then copied into its place, so a power cut during
// the copy left no working Jollycade.exe. Now a whole copy of the new exe is on disk before
// anything is moved. Here the power "goes" (the swap stops dead) before each rename in turn.
func TestUpdateSurvivesPowerCut(t *testing.T) {
	t.Setenv("JOLLYCADE_FAKE_UPDATE", "1")
	oldExe, newExe := []byte("MZold, the version that is running"), fakeExe("new")
	for cut := 1; cut <= 3; cut++ { // 3: no power cut, the swap has two renames
		a := v2App(t)
		f := newFakeRelease(t, "99.0.0", newExe)
		a.cfg.UpdateURL = f.srv.URL + "/release/"
		exe := filepath.Join(a.dir, "Jollycade.exe")
		os.WriteFile(exe, oldExe, 0o755)
		oldSelf, oldRun, oldRename := selfExe, relaunch, swapRename
		selfExe, relaunch = func() (string, error) { return exe, nil }, func(string) {}
		calls := 0
		swapRename = func(from, to string) error {
			if calls++; calls == cut {
				panic("power cut")
			}
			return os.Rename(from, to)
		}
		func() {
			defer func() { recover(); selfExe, relaunch, swapRename = oldSelf, oldRun, oldRename }()
			a.installUpdate()
		}()

		at, _ := os.ReadFile(exe)
		staged, _ := os.ReadFile(exe + ".new")
		var kept []byte
		if m, _ := filepath.Glob(a.p("backup", "versions", "*.exe")); len(m) == 1 {
			kept, _ = os.ReadFile(m[0])
		}
		switch cut {
		case 1: // before the running exe is moved: it is untouched, and the new one is already whole beside it
			if !bytes.Equal(at, oldExe) || !bytes.Equal(staged, newExe) {
				t.Fatalf("power cut before the swap: exe is the old one: %v, a whole new exe is ready: %v", bytes.Equal(at, oldExe), bytes.Equal(staged, newExe))
			}
		case 2: // between the two renames: both versions are on disk, whole. Nothing is half-written
			if at != nil || !bytes.Equal(kept, oldExe) || !bytes.Equal(staged, newExe) {
				t.Fatalf("power cut mid-swap: exe present: %v, old one whole in backup: %v, new one whole: %v", at != nil, bytes.Equal(kept, oldExe), bytes.Equal(staged, newExe))
			}
		case 3:
			if !bytes.Equal(at, newExe) || !bytes.Equal(kept, oldExe) || exists(exe+".new") {
				t.Fatalf("finished update: new exe in place: %v, old one kept: %v, staging file left: %v", bytes.Equal(at, newExe), bytes.Equal(kept, oldExe), exists(exe+".new"))
			}
		}
	}
}

// When the new exe cannot be put in place, the old one goes back and nothing is left behind.
func TestUpdatePutsOldExeBack(t *testing.T) {
	t.Setenv("JOLLYCADE_FAKE_UPDATE", "1")
	a := v2App(t)
	f := newFakeRelease(t, "99.0.0", fakeExe("new"))
	a.cfg.UpdateURL = f.srv.URL + "/release/"
	exe := filepath.Join(a.dir, "Jollycade.exe")
	os.WriteFile(exe, []byte("MZold"), 0o755)
	oldSelf, oldRun, oldRename := selfExe, relaunch, swapRename
	started := false
	selfExe, relaunch = func() (string, error) { return exe, nil }, func(string) { started = true }
	swapRename = func(from, to string) error {
		if strings.HasSuffix(from, ".new") {
			return fmt.Errorf("the disk says no")
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { selfExe, relaunch, swapRename = oldSelf, oldRun, oldRename })
	if _, err := a.installUpdate(); err == nil || !strings.Contains(err.Error(), "put back") {
		t.Fatalf("a failed swap should say the old exe was put back: %v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "MZold" || started || exists(exe+".new") {
		t.Fatalf("after a failed swap: exe %q, new one started: %v, staging file left: %v", b, started, exists(exe+".new"))
	}
}

// A server that stays connected and sends nothing more used to hold a download, and with it the
// update, for ever. A slow download that keeps sending must still be left to finish.
func TestDownloadGivesUpWhenNothingArrives(t *testing.T) {
	old := downloadIdle
	downloadIdle = 400 * time.Millisecond
	t.Cleanup(func() { downloadIdle = old })
	chunk := make([]byte, 30000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl := w.(http.Flusher)
		switch r.URL.Path {
		case "/silent": // answers, sends a part, then nothing
			w.Header().Set("Content-Length", "5000000")
			w.Write(chunk)
			fl.Flush()
			<-r.Context().Done()
		case "/mute": // connects and never answers at all
			<-r.Context().Done()
		case "/slow": // takes three times the idle limit in all, but never goes quiet for that long
			for i := 0; i < 8; i++ {
				w.Write(chunk)
				fl.Flush()
				time.Sleep(150 * time.Millisecond)
			}
		}
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	for _, p := range []string{"/silent", "/mute"} {
		done := make(chan error, 1)
		go func() { done <- downloadFile(srv.URL+p, filepath.Join(dir, "x.zip"), nil) }()
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), "nothing arrived") {
				t.Fatalf("%s: want a stalled-download error, got %v", p, err)
			}
		case <-time.After(10 * time.Second):
			srv.CloseClientConnections() // or the server waits for this download for ever and the test never ends
			t.Fatalf("%s: the download is still waiting after 10 seconds", p)
		}
		if exists(filepath.Join(dir, "x.zip")) {
			t.Fatalf("%s: a stalled download was kept as a finished file", p)
		}
	}
	slow := filepath.Join(dir, "slow.zip")
	if err := downloadFile(srv.URL+"/slow", slow, nil); err != nil {
		t.Fatalf("a slow download that keeps sending was cut off: %v", err)
	}
	if st, err := os.Stat(slow); err != nil || st.Size() != 8*30000 {
		t.Fatalf("slow download: %v %v", st, err)
	}
}
