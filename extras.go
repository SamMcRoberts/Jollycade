package main

// Menu tones and the idle screensaver.

import (
	"encoding/json"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// polycadeData is where the Polycade app keeps its own settings and media, when it is installed.
func polycadeData() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "polycade")
}

type tuneNote struct {
	Note string `json:"note"`
	Dur  int    `json:"dur"`
}

// tune returns the note list the menu steps through, one note per move. A sounds.json of the user's own wins;
// on a Polycade the list Polycade itself uses is read in place; otherwise the UI plays its built-in pattern.
func (a *App) tune() (notes []tuneNote, source string) {
	cands := [][2]string{{a.p("data", "sounds.json"), "custom"}}
	if d := polycadeData(); d != "" && a.polycade() {
		cands = append(cands, [2]string{filepath.Join(d, "config", "sounds.json"), "polycade"}, [2]string{filepath.Join(d, "config", "sounds.default.json"), "polycade"})
	}
	for _, c := range cands {
		b, err := os.ReadFile(c[0])
		if err != nil {
			continue
		}
		var f struct {
			Sounds []tuneNote `json:"sounds"`
		}
		if json.Unmarshal(b, &f) == nil && len(f.Sounds) > 0 {
			if len(f.Sounds) > 2000 {
				f.Sounds = f.Sounds[:2000]
			}
			return f.Sounds, c[1]
		}
	}
	return nil, "builtin"
}

// mediaKind sniffs a file: "video", "image" or "". Polycade stores its media without usable extensions.
func mediaKind(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	ct := http.DetectContentType(buf[:n])
	switch {
	case strings.HasPrefix(ct, "video/"):
		return "video"
	case strings.HasPrefix(ct, "image/"):
		return "image"
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".mp4", ".webm", ".m4v", ".mov":
		return "video"
	}
	return ""
}

type saverFile struct{ path, kind string }

// saverFiles: the user's own files in the "screensaver" folder, else the attract-mode media Polycade downloaded.
func (a *App) saverFiles() (files []saverFile, source string) {
	a.stMu.Lock()
	attract := a.st.Attract
	a.stMu.Unlock()
	if attract {
		return nil, "attract"
	}
	return a.chosenSaver()
}

// chosenSaver is the screensaver picked in Settings, attract mode aside.
func (a *App) chosenSaver() (files []saverFile, source string) {
	a.stMu.Lock()
	mode, id := a.st.SaverMode, a.st.SaverID
	a.stMu.Unlock()
	own := func() []saverFile { return mediaIn(a.p("screensaver")) }
	isPoly := a.polycade()
	poly := func() []saverFile {
		if d := polycadeData(); isPoly && d != "" {
			return mediaIn(filepath.Join(d, "media"))
		}
		return nil
	}
	switch mode {
	case "games":
		return nil, "games"
	case "scene":
		return nil, "scenes"
	case "polycade":
		if f := mediaIn(a.saverDir(id)); len(f) > 0 {
			return f, "gallery"
		}
	case "folder":
		if f := own(); len(f) > 0 {
			return f, "folder"
		}
	case "current":
		if f := poly(); len(f) > 0 {
			return f, "polycade"
		}
	}
	// automatic, and the fallback when the chosen one has gone missing
	if f := own(); len(f) > 0 {
		return f, "folder"
	}
	if f := poly(); len(f) > 0 {
		return f, "polycade"
	}
	if !isPoly { // a PC that is not a Polycade starts on Jollycade's own screensavers
		return nil, "scenes"
	}
	return nil, "games"
}

func (a *App) saverMinutes() int {
	a.stMu.Lock()
	defer a.stMu.Unlock()
	return a.saverMinutesLocked()
}

// saverMinutesLocked is saverMinutes for callers that already hold stMu.
func (a *App) saverMinutesLocked() int {
	switch {
	case a.st.Saver < 0:
		return 0
	case a.st.Saver == 0:
		return 3 // the same wait Polycade uses
	}
	return a.st.Saver
}

func (a *App) extraRoutes(h func(string, http.HandlerFunc)) {
	h("/api/log", func(w http.ResponseWriter, r *http.Request) { // lets the screen side leave a line in arcade.log
		m := r.URL.Query().Get("m")
		if len(m) > 200 {
			m = m[:200]
		}
		logf("ui: %s", m)
		writeJSON(w, map[string]any{"ok": true})
	})
	h("/api/tune", func(w http.ResponseWriter, r *http.Request) {
		n, src := a.tune()
		if n == nil {
			n = []tuneNote{}
		}
		writeJSON(w, map[string]any{"sounds": n, "source": src})
	})
	h("/api/saver", func(w http.ResponseWriter, r *http.Request) {
		files, src := a.saverFiles()
		if src == "attract" {
			writeJSON(w, map[string]any{"items": a.attractRun(60), "source": src})
			return
		}
		if src == "scenes" { // drawn by the menu: the one chosen, or all of them in a new order each time
			a.stMu.Lock()
			one := a.st.SaverScene
			a.stMu.Unlock()
			items := []map[string]any{}
			for _, sc := range saverScenes {
				if one == "" || one == sc.ID {
					items = append(items, map[string]any{"kind": "scene", "scene": sc.ID})
				}
			}
			rand.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
			writeJSON(w, map[string]any{"items": items, "source": src})
			return
		}
		items := []map[string]any{}
		for i, f := range files {
			items = append(items, map[string]any{"src": "saver?i=" + strconv.Itoa(i), "kind": f.kind})
		}
		if len(items) == 0 { // nothing to loop: show off the library instead
			hid := a.hiddenSnap()
			a.mu.RLock()
			var pool []*Game
			for _, g := range a.games {
				if g.PrimAll && !g.Hidden && !hid.has(g) && (g.Video != "" || g.Image != "") {
					pool = append(pool, g)
				}
			}
			a.mu.RUnlock()
			rand.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
			sort.SliceStable(pool, func(i, j int) bool { return (pool[i].Video != "") && (pool[j].Video == "") })
			if len(pool) > 40 {
				pool = pool[:40]
			}
			rand.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
			for _, g := range pool {
				it := map[string]any{"src": "img?id=" + g.ID, "kind": "image", "title": g.Title, "sys": systemByID[g.Sys].Name}
				if g.Video != "" {
					it["src"], it["kind"] = "img?id="+g.ID+"&k=video", "video"
				}
				items = append(items, it)
			}
		}
		writeJSON(w, map[string]any{"items": items, "source": src})
	})
	h("/saver", func(w http.ResponseWriter, r *http.Request) {
		files, _ := a.saverFiles()
		i, err := strconv.Atoi(r.URL.Query().Get("i"))
		if err != nil || i < 0 || i >= len(files) {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, files[i].path)
	})
}

// attractRun picks a random run of games for attract mode. Games that have a
// video or a picture come first in the draw, so a library with any media at all
// never shows an empty stage; a library with none still scrolls, on titles alone.
func (a *App) attractRun(n int) []map[string]any {
	hid := a.hiddenSnap()
	a.mu.RLock()
	var rich, plain []*Game
	for _, g := range a.games {
		if !g.PrimAll || g.Hidden || hid.has(g) {
			continue
		}
		if g.Video != "" || g.Image != "" {
			rich = append(rich, g)
		} else {
			plain = append(plain, g)
		}
	}
	a.mu.RUnlock()
	rand.Shuffle(len(rich), func(i, j int) { rich[i], rich[j] = rich[j], rich[i] })
	rand.Shuffle(len(plain), func(i, j int) { plain[i], plain[j] = plain[j], plain[i] })
	pool := append(rich, plain...)
	if len(pool) > n {
		pool = pool[:n]
	}
	rand.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	items := []map[string]any{}
	for _, g := range pool {
		items = append(items, map[string]any{"id": g.ID, "title": g.Title, "sys": systemByID[g.Sys].Name, "year": g.Year, "genre": g.Genre,
			"players": g.Players, "image": g.Image != "", "video": g.Video != "", "marquee": g.Marquee != ""})
	}
	return items
}
