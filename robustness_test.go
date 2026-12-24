package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// An unreadable state file must be kept for recovery, not silently replaced.
func TestStateFileIsKeptWhenUnreadable(t *testing.T) {
	a := &App{dir: t.TempDir()}
	os.MkdirAll(a.p("data"), 0o755)
	bad := `{"fav": {"x": true}` // truncated
	os.WriteFile(a.p("data", "state.json"), []byte(bad), 0o644)
	a.loadState()
	if len(a.st.Fav) != 0 {
		t.Fatal("partial state was used")
	}
	kept, _ := filepath.Glob(a.p("data", "state.json.bad-*"))
	if len(kept) != 1 {
		t.Fatalf("the unreadable state was not kept: %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); string(b) != bad {
		t.Fatalf("kept file changed: %q", b)
	}
}

// An unreadable config must survive the save that loadConfig does at start.
func TestConfigFileIsKeptWhenUnreadable(t *testing.T) {
	a := &App{dir: t.TempDir()}
	bad := `{"romRoots": ["D:\\roms"`
	os.WriteFile(a.p("config.json"), []byte(bad), 0o644)
	a.loadConfig()
	kept, _ := filepath.Glob(a.p("config.json.bad-*"))
	if len(kept) != 1 {
		t.Fatalf("the unreadable config was not kept: %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); string(b) != bad {
		t.Fatalf("kept file changed: %q", b)
	}
}

func TestWriteFileSyncReplacesAtomically(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(p, []byte("old"), 0o644)
	if err := writeFileSync(p, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Fatalf("content: %q", b)
	}
	if left, _ := filepath.Glob(p + ".*"); len(left) != 0 {
		t.Fatalf("temporary file left behind: %v", left)
	}
	// many saves at once: whichever lands last, the file is one whole write
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			writeFileSync(p, []byte(strings.Repeat(string(rune('a'+i%26)), 1+i*500)), 0o644)
		}()
	}
	wg.Wait()
	b, _ := os.ReadFile(p)
	if len(b) == 0 || strings.Trim(string(b), string(b[0])) != "" {
		t.Fatalf("mixed-up content after saves at once: %d bytes", len(b))
	}
	if left, _ := filepath.Glob(p + ".*"); len(left) != 0 {
		t.Fatalf("temporary files left behind: %v", left)
	}
}

// A cabinet that is never restarted must still not grow its log forever.
func TestLogRotatesWhileRunning(t *testing.T) {
	dir := t.TempDir()
	logMu.Lock()
	oldPath, oldFile, oldBytes := logPath, logFile, logBytes
	logFile = nil
	logPath = filepath.Join(dir, "arcade.log")
	openLog(logPath)
	logMu.Unlock()
	big := strings.Repeat("x", 64<<10)
	for i := 0; i < 20; i++ {
		logf("%s", big)
	}
	logMu.Lock()
	size := logBytes
	logFile.Close()
	logPath, logFile, logBytes = oldPath, oldFile, oldBytes
	logMu.Unlock()
	if size > maxLogBytes {
		t.Fatalf("log was not rotated at %d bytes", size)
	}
	if st, err := os.Stat(filepath.Join(dir, "arcade.log.old")); err != nil || st.Size() == 0 {
		t.Fatalf("rotated log missing: %v", err)
	}
}
