package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// makePDF is a real PDF of upright pages, each with a filled box: enough for a reader to
// open, count and draw.
func makePDF(pages int) []byte {
	var b bytes.Buffer
	var offs []int
	obj := func(body string) {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offs), body)
	}
	b.WriteString("%PDF-1.4\n")
	kids := ""
	for i := 0; i < pages; i++ {
		kids += fmt.Sprintf("%d 0 R ", 3+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, pages))
	for i := 0; i < pages; i++ {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 420] /Contents %d 0 R >>", 4+2*i))
		ops := fmt.Sprintf("0.2 0.4 0.9 rg %d 40 60 60 re f", 20+40*i)
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(ops), ops))
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, xref)
	return b.Bytes()
}

var fakePDF = makePDF(4)

// fakeIA is a stand-in Internet Archive: the NES manual pack as loose files, the Retrokit
// NES zip's listing in the archive's own unclosed-row HTML, a search that knows Beta, and
// the files themselves. asked counts the requests by path.
type fakeIA struct {
	srv   *httptest.Server
	mu    sync.Mutex
	asked map[string]int
	down  bool // answer nothing
}

func (f *fakeIA) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for p, c := range f.asked {
		if strings.HasPrefix(p, prefix) {
			n += c
		}
	}
	return n
}

func newFakeIA(t *testing.T) *fakeIA {
	t.Helper()
	f := &fakeIA{asked: map[string]int{}}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(fakePDF) }))
	t.Cleanup(other.Close)
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.asked[r.URL.Path]++
		down := f.down
		f.mu.Unlock()
		if down {
			http.Error(w, "down", 503)
			return
		}
		switch p := r.URL.Path; {
		case p == "/metadata/NESManuals/files":
			// the real list: originals, what the archive derived from them, and other files
			w.Write([]byte(`{"result":[
				{"name":"Beta (Japan).pdf","source":"original","format":"Image Container PDF","size":"300"},
				{"name":"Beta (USA).pdf","source":"original","format":"Image Container PDF","size":"` + fmt.Sprint(len(fakePDF)) + `"},
				{"name":"Beta (USA)_text.pdf","source":"derivative","format":"Additional Text PDF","size":"900"},
				{"name":"Beta (USA)_jp2.zip","source":"derivative","format":"Single Page Processed JP2 ZIP","size":"5000"},
				{"name":"Beta Blockers (USA).pdf","source":"original","format":"Image Container PDF","size":"400"},
				{"name":"Legend of Alpha, The (USA).pdf","source":"original","format":"Image Container PDF","size":"500"},
				{"name":"Not a PDF (USA).pdf","source":"original","format":"Image Container PDF","size":"20"},
				{"name":"Elsewhere (USA).pdf","source":"original","format":"Image Container PDF","size":"20"},
				{"name":"Huge (USA).pdf","source":"original","format":"Image Container PDF","size":"999999999999"},
				{"name":"NESManuals_meta.xml","source":"original","format":"Metadata","size":"100"}]}`))
		case p == "/download/retrokit-manuals/nes/nes-compressed.zip/":
			w.Write([]byte(`<html><body><h1>listing of nes-compressed.zip</h1><table class="archext"><tr><th>file<th>as jpg<th>timestamp<th>size
<tr><td><a href="//archive.org/download/retrokit-manuals/nes/nes-compressed.zip/Beta%20%28en%29.pdf">Beta (en).pdf</a><td><td>2022-02-01 20:19<td id="size">823913
<tr><td><a href="//archive.org/download/retrokit-manuals/nes/nes-compressed.zip/Crack%27ed%20%28en%29.pdf">Crack'ed (en).pdf</a><td><td>2022-02-01 20:19<td id="size">367280
<tr><td><a href="//archive.org/download/retrokit-manuals/nes/nes-compressed.zip/notes.txt">notes.txt</a><td><td>2022-02-01 20:19<td id="size">12
</table><p>2 files, 1191193 bytes</p></body></html>`))
		case p == "/advancedsearch.php":
			if strings.Contains(r.URL.Query().Get("q"), "beta") {
				w.Write([]byte(`{"response":{"numFound":3,"docs":[
					{"identifier":"beta-soundtrack","title":"Beta OST","downloads":9000},
					{"identifier":"beta-players-guide","title":["Beta Player's Guide (1990)"],"downloads":50},
					{"identifier":"NESManuals","title":"NES Manuals","downloads":40}]}}`))
				return
			}
			w.Write([]byte(`{"response":{"numFound":0,"docs":[]}}`))
		case p == "/metadata/beta-players-guide/files":
			w.Write([]byte(`{"result":[
				{"name":"beta-players-guide.pdf","source":"derivative","format":"Text PDF","size":"70"},
				{"name":"scan/Beta Guide.pdf","source":"original","format":"Image Container PDF","size":"` + fmt.Sprint(len(fakePDF)) + `"},
				{"name":"__ia_thumb.jpg","source":"original","format":"Item Tile","size":"9"}]}`))
		case p == "/metadata/beta-soundtrack/files":
			w.Write([]byte(`{"result":[{"name":"01.mp3","source":"original","format":"VBR MP3","size":"70"}]}`))
		case p == "/download/NESManuals/Not a PDF (USA).pdf":
			w.Write([]byte("<html>Item not available</html>"))
		case p == "/download/NESManuals/Elsewhere (USA).pdf":
			http.Redirect(w, r, other.URL+"/x.pdf", http.StatusFound)
		case strings.HasPrefix(p, "/download/") && strings.HasSuffix(p, ".pdf"):
			w.Header().Set("Content-Type", "application/pdf")
			w.Write(fakePDF)
		default:
			http.NotFound(w, r)
		}
	}))
	old := iaBase
	iaBase = f.srv.URL
	t.Cleanup(func() { iaBase = old; f.srv.Close() })
	return f
}

type guideRow struct {
	N      int
	Title  string
	Source string
	Size   int64
	Near   bool
}

func guideAsk(t *testing.T, a *App, query string) (rows []guideRow, ok bool, msg string) {
	t.Helper()
	w := httptest.NewRecorder()
	a.hGuide(w, httptest.NewRequest("GET", "/api/guide?"+query, nil))
	var r struct {
		OK    bool
		Error string
		Notes []string
		Cands []guideRow
	}
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("%s: %v: %s", query, err, w.Body.String())
	}
	return r.Cands, r.OK, r.Error + strings.Join(r.Notes, " ")
}

func rowTitles(rows []guideRow) string {
	var s []string
	for _, r := range rows {
		s = append(s, r.Title)
	}
	return strings.Join(s, " | ")
}

// The whole of Guidebook without the page: the packs and the search are asked, one is
// fetched to look at, saved, read as the game's manual, and removed again.
func TestGuidebook(t *testing.T) {
	a, _ := uiApp(t)
	withLibrary(t, a)
	ia := newFakeIA(t)
	beta := gameNamed(t, a, "Beta")
	saved := filepath.Join(a.dir, "data", "guides", "nes", "Beta.pdf")
	if got := a.guideFile(beta); got != saved {
		t.Fatalf("a guidebook for Beta would be kept at %q", got)
	}

	rows, ok, msg := guideAsk(t, a, "id="+beta.ID+"&find=1")
	if !ok {
		t.Fatal(msg)
	}
	// its own name first (the English copy before the Japanese one), the search's guide
	// next, then nothing else: not the soundtrack ahead of the guide, not the pack itself
	// as a search result, not the archive's derived copies, not "Beta Blockers"
	if got, want := rowTitles(rows), "Beta (USA) | Beta (Japan) | Beta (en) | Beta Player's Guide (1990) | Beta OST"; got != want {
		t.Fatalf("on offer:\n got %s\nwant %s", got, want)
	}
	if rows[0].Source != "NES Manuals, Internet Archive" || rows[2].Source != "Retrokit manuals library, Internet Archive" || rows[2].Size != 823913 || rows[3].Source != "Internet Archive" {
		t.Fatalf("sources and sizes: %+v", rows)
	}
	for _, r := range rows {
		if r.Near {
			t.Fatalf("%q is this game's name, not a near one", r.Title)
		}
	}

	// asking again is answered from the list in hand, and from the kept index after that
	guideAsk(t, a, "id="+beta.ID+"&find=1")
	if n := ia.count("/metadata/NESManuals"); n != 1 {
		t.Fatalf("the pack's list was read %d times", n)
	}
	if !exists(filepath.Join(a.guideRoot(), "index", "NESManuals.json")) || !exists(filepath.Join(a.guideRoot(), "index", "retrokit-manuals_nes_nes-compressed.zip.json")) {
		t.Fatal("the packs' lists were not kept on the disk")
	}

	// look at the first: fetched once, served to the reader as a PDF
	if _, ok, msg := guideAsk(t, a, "id="+beta.ID+"&get=0"); !ok {
		t.Fatal(msg)
	}
	guideAsk(t, a, "id="+beta.ID+"&get=0")
	if n := ia.count("/download/NESManuals/Beta (USA).pdf"); n != 1 {
		t.Fatalf("the manual was fetched %d times", n)
	}
	w := httptest.NewRecorder()
	a.hGuideLook(w, httptest.NewRequest("GET", "/guide?id="+beta.ID+"&n=0", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/pdf" || w.Body.String() != string(fakePDF) {
		t.Fatalf("the reader got %d %s, %d bytes", w.Code, w.Header().Get("Content-Type"), w.Body.Len())
	}
	if exists(saved) {
		t.Fatal("looking saved it")
	}
	if _, kind := a.manualFor(beta); kind != "" {
		t.Fatal("Beta has a manual before one is saved")
	}

	// a search result is an item: its own scan is the PDF, not the archive's derived one
	if _, ok, msg := guideAsk(t, a, "id="+beta.ID+"&get=3"); !ok {
		t.Fatal(msg)
	}
	if n := ia.count("/download/beta-players-guide/scan/Beta Guide.pdf"); n != 1 {
		t.Fatalf("the guide's own scan was fetched %d times", n)
	}
	// one with no PDF at all says so
	if _, ok, msg := guideAsk(t, a, "id="+beta.ID+"&get=4"); ok || !strings.Contains(msg, "no PDF") {
		t.Fatalf("an item without a PDF: %v %s", ok, msg)
	}

	// save, and it is the game's guidebook
	if _, ok, msg := guideAsk(t, a, "id="+beta.ID+"&save=0"); !ok {
		t.Fatal(msg)
	}
	if string(mustRead(t, saved)) != string(fakePDF) {
		t.Fatal("the saved guidebook is not the file that was looked at")
	}
	if p, kind := a.manualFor(beta); p != saved || kind != "pdf" {
		t.Fatalf("Beta's manual: %q %q", p, kind)
	}
	w = httptest.NewRecorder()
	a.hGame(w, httptest.NewRequest("GET", "/api/game?id="+beta.ID, nil))
	var d struct {
		Manual               string
		CanGuide, GuideSaved bool
	}
	json.Unmarshal(w.Body.Bytes(), &d)
	if d.Manual != "pdf" || !d.CanGuide || !d.GuideSaved {
		t.Fatalf("Beta's page: %+v", d)
	}

	// a manual kept with the ROMs shows without one saved, and Remove leaves it alone
	with := filepath.Join(filepath.Dir(beta.Path), "manuals", "Beta.pdf")
	os.MkdirAll(filepath.Dir(with), 0o755)
	os.WriteFile(with, fakePDF, 0o644)
	if _, ok, msg := guideAsk(t, a, "id="+beta.ID+"&remove=1"); !ok {
		t.Fatal(msg)
	}
	if exists(saved) || !exists(with) {
		t.Fatal("Remove should take the saved guidebook and nothing else")
	}
	if p, _ := a.manualFor(beta); p != with {
		t.Fatalf("after Remove the manual with the ROMs should show, got %q", p)
	}

	// the words the owner typed, in place of the game's name
	rows, _, _ = guideAsk(t, a, "id="+beta.ID+"&find=1&q=legend+alpha")
	if got := rowTitles(rows); got != "Legend of Alpha, The (USA)" {
		t.Fatalf("for the typed words: %s", got)
	}
	// that was a new list: what the first one fetched to look at is cleared away
	if left, _ := os.ReadDir(a.guideLookDir()); len(left) != 0 {
		t.Fatalf("%d files left in the look folder", len(left))
	}

	if !guarded["/api/guide"] {
		t.Fatal("Guidebook is not behind the lock")
	}
	// store games have no file name to keep one under
	if a.guideFile(&Game{Sys: "steam", Path: "steam://rungameid/1"}) != "" {
		t.Fatal("a store game should have no guidebook file")
	}
}

// What must never be kept: something that is not a PDF, something from another site,
// something far too big. And a list the page no longer has is not acted on.
func TestGuidebookRefusals(t *testing.T) {
	a, _ := uiApp(t)
	withLibrary(t, a)
	newFakeIA(t)
	beta := gameNamed(t, a, "Beta")
	if _, ok, _ := guideAsk(t, a, "id="+beta.ID+"&save=0"); ok {
		t.Fatal("saved from a list that was never made")
	}
	for words, why := range map[string]string{"not+pdf": "not a PDF", "elsewhere": "another site", "huge": "more than Jollycade fetches"} {
		rows, _, _ := guideAsk(t, a, "id="+beta.ID+"&find=1&q="+words)
		if len(rows) != 1 {
			t.Fatalf("%s: %d found", words, len(rows))
		}
		for _, verb := range []string{"get", "save"} {
			if _, ok, msg := guideAsk(t, a, "id="+beta.ID+"&"+verb+"=0"); ok || !strings.Contains(msg, why) {
				t.Fatalf("%s %s: %v %q, want a refusal saying %q", verb, words, ok, msg, why)
			}
		}
	}
	if _, ok, _ := guideAsk(t, a, "id="+beta.ID+"&get=7"); ok {
		t.Fatal("fetched a candidate the list does not have")
	}
	if exists(a.guideFile(beta)) {
		t.Fatal("something was saved")
	}
	if left, _ := filepath.Glob(filepath.Join(a.guideLookDir(), "*")); len(left) != 0 {
		t.Fatalf("refused files were left behind: %v", left)
	}
	w := httptest.NewRecorder()
	a.hGuideLook(w, httptest.NewRequest("GET", "/guide?id="+beta.ID+"&n=0", nil))
	if w.Code != 404 {
		t.Fatalf("the reader was given a file that was never fetched: %d", w.Code)
	}
}

// With the archive down, a pack's list kept from before still answers, old as it is, and
// a pack never read says what happened without asking again at once.
func TestGuideIndexKept(t *testing.T) {
	a, _ := uiApp(t)
	withLibrary(t, a)
	ia := newFakeIA(t)
	beta := gameNamed(t, a, "Beta")
	guideAsk(t, a, "id="+beta.ID+"&find=1")
	// a later run, a long time later: nothing in memory, the kept lists out of date
	a.guideSlots, a.guideSess = nil, nil
	for _, name := range []string{"NESManuals.json", "retrokit-manuals_nes_nes-compressed.zip.json"} {
		p := filepath.Join(a.guideRoot(), "index", name)
		var ix guideIndex
		json.Unmarshal(mustRead(t, p), &ix)
		ix.At = time.Now().Add(-2 * guideIndexFor).Unix()
		b, _ := json.Marshal(ix)
		os.WriteFile(p, b, 0o644)
	}
	ia.mu.Lock()
	ia.down = true
	ia.mu.Unlock()
	rows, ok, msg := guideAsk(t, a, "id="+beta.ID+"&find=1")
	if !ok || !strings.HasPrefix(rowTitles(rows), "Beta (USA) | Beta (Japan) | Beta (en)") || !strings.Contains(msg, "did not answer for everything") {
		t.Fatalf("with the archive down: %v %q %s", ok, msg, rowTitles(rows))
	}
	n := ia.count("/metadata/NESManuals")
	guideAsk(t, a, "id="+beta.ID+"&find=1&again=1")
	if ia.count("/metadata/NESManuals") != n {
		t.Fatal("a pack that just failed was asked again at once")
	}
	// back up: the list is read afresh and kept with today's date
	ia.mu.Lock()
	ia.down = false
	ia.mu.Unlock()
	a.guideSlots = nil
	guideAsk(t, a, "id="+beta.ID+"&find=1&again=1")
	var ix guideIndex
	json.Unmarshal(mustRead(t, filepath.Join(a.guideRoot(), "index", "NESManuals.json")), &ix)
	if time.Since(time.Unix(ix.At, 0)) > time.Minute || len(ix.Files) != 7 {
		t.Fatalf("the list read afresh: %d files, dated %v", len(ix.Files), time.Unix(ix.At, 0))
	}
}

// How a ROM's name finds its manual in a pack: the name as ROM sets write it, the same
// words in another order, near names marked as such, and nothing for a different game.
func TestGuideMatching(t *testing.T) {
	ix := &guideIndex{}
	for _, n := range []string{
		"Legend of Zelda, The (USA).pdf", "Legend of Zelda, The (Europe).pdf", "Legend of Zelda, The (Japan).pdf",
		"GoldenEye 007 (USA).pdf", "Super Mario Bros. (World).pdf", "Super Mario Bros. 3 (USA).pdf", "Super Mario Bros. + Duck Hunt (USA).pdf",
		"sub/Kirby's Adventure (en,fr).pdf", "pacman.pdf", "Tetris (USA).pdf", "Sonic The Hedgehog 2 (USA, Europe).pdf",
	} {
		ix.Files = append(ix.Files, guideFile{Name: n})
	}
	ix.build()
	p := iaPack("X", "Pack")
	list := func(g *Game, typed []string) string {
		var s []string
		for _, c := range packCands(p, ix, g, typed) {
			t := c.Title
			if c.Near {
				t = "~" + t
			}
			s = append(s, t)
		}
		return strings.Join(s, " | ")
	}
	for _, c := range []struct {
		g    Game
		want string
	}{
		{Game{Title: "The Legend of Zelda", Tags: "(USA)", Path: "/r/nes/Legend of Zelda, The (USA).nes"}, "Legend of Zelda, The (USA) | Legend of Zelda, The (Europe) | Legend of Zelda, The (Japan)"},
		{Game{Title: "The Legend of Zelda", Tags: "(Japan)", Path: "/r/nes/Legend of Zelda, The (Japan).nes"}, "Legend of Zelda, The (Japan) | Legend of Zelda, The (USA) | Legend of Zelda, The (Europe)"},
		{Game{Title: "007 - GoldenEye", Path: "/r/n64/007 - GoldenEye (USA).z64"}, "GoldenEye 007 (USA)"},
		{Game{Title: "Super Mario Bros.", Path: "/r/nes/Super Mario Bros. (World).nes"}, "Super Mario Bros. (World)"},
		{Game{Title: "Kirbys Adventure", Path: "/r/nes/Kirby's Adventure (USA).nes"}, "Kirby's Adventure (en,fr)"},
		{Game{Title: "Pac-Man", Path: "/r/mame/pacman.zip"}, "pacman"}, // an arcade pack names files after the sets
		{Game{Title: "Sonic The Hedgehog", Path: "/r/genesis/Sonic The Hedgehog (USA).md"}, "~Sonic The Hedgehog 2 (USA, Europe)"},
		{Game{Title: "Tetris 2", Path: "/r/nes/Tetris 2 (USA).nes"}, "~Tetris (USA)"},
		{Game{Title: "Contra", Path: "/r/nes/Contra (USA).nes"}, ""},
		{Game{Title: "A", Path: "/r/nes/A.nes"}, ""},
	} {
		if got := list(&c.g, nil); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.g.Title, got, c.want)
		}
	}
	if got := list(&Game{Title: "Whatever"}, guideWords("mario bros")); got != "Super Mario Bros. (World) | Super Mario Bros. 3 (USA) | Super Mario Bros. + Duck Hunt (USA)" {
		t.Errorf("typed words: %q", got)
	}
	if got := list(&Game{Title: "Whatever"}, guideWords("the")); got != "" {
		t.Errorf("typed words with nothing to go by: %q", got)
	}
	// the address of a file in a subfolder, and of one inside a zip
	if got := p.fileURL("sub/Kirby's Adventure (en,fr).pdf"); got != iaBase+"/download/X/sub/Kirby%27s%20Adventure%20%28en%2Cfr%29.pdf" {
		t.Errorf("a loose file's address: %s", got)
	}
	if got := retrokit("nes").fileURL("a/b (en).pdf"); got != iaBase+"/download/retrokit-manuals/nes/nes-compressed.zip/a%2Fb%20%28en%29.pdf" {
		t.Errorf("a zipped file's address: %s", got)
	}
}

// Only the archive and its own file servers are ever asked.
func TestGuideHosts(t *testing.T) {
	old := iaBase
	iaBase = "https://archive.org"
	defer func() { iaBase = old }()
	for u, want := range map[string]bool{
		"https://archive.org/download/x/y.pdf":             true,
		"https://ia601901.us.archive.org/28/items/x/y.pdf": true,
		"http://archive.org/download/x/y.pdf":              false,
		"https://archive.org.evil.example/x.pdf":           false,
		"https://evilarchive.org/x.pdf":                    false,
		"https://archive.org:8443/x.pdf":                   false,
		"file:///c:/windows/win.ini":                       false,
	} {
		req, err := http.NewRequest("GET", u, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := guideHostOK(req.URL); got != want {
			t.Errorf("%s: allowed %v, want %v", u, got, want)
		}
	}
	if _, err := guideGet(context.Background(), "https://example.com/x.pdf"); err == nil {
		t.Error("asked a site that is not the archive")
	}
}

// BenchmarkGuideMatch: one game looked for in a pack of 3,000 manuals, by its name (a map
// lookup) and by words when the name is not there (a pass over the list).
func BenchmarkGuideMatch(b *testing.B) {
	ix := &guideIndex{}
	for i := 0; i < 3000; i++ {
		ix.Files = append(ix.Files, guideFile{Name: fmt.Sprintf("Game Number %d - The Sequel (USA).pdf", i)})
	}
	ix.build()
	p := iaPack("X", "Pack")
	hit, miss := &Game{Title: "Game Number 1500 - The Sequel", Path: "/r/nes/Game Number 1500 - The Sequel (USA).nes"}, &Game{Title: "Nowhere To Be Found", Path: "/r/nes/Nowhere To Be Found (USA).nes"}
	b.Run("by name", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if len(packCands(p, ix, hit, nil)) != 1 {
				b.Fatal("not found")
			}
		}
	})
	b.Run("by words", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if len(packCands(p, ix, miss, nil)) != 0 {
				b.Fatal("found")
			}
		}
	})
}
