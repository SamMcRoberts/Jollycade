package main

// Guidebooks: a game's instruction booklet, found online and kept to read from the menu.
//
// A game's page asks the Internet Archive what it has for the game. Two kinds of place
// are asked: the manual packs people have put there for a whole system (one item or zip
// holding a PDF per game, named the way ROM sets name games), and the archive's own
// search, which also turns up single booklets and strategy guides for any system. The
// owner looks at one, and Save keeps it:
//
//	data\guides\<system folder>\<rom name>.pdf     the saved guidebook
//	data\guides\index\<pack>.json                  a pack's list of files, kept 30 days
//	data\guides\look\<n>.pdf                       copies fetched to look at, cleared at each start
//
// A saved guidebook is a plain file: delete it, or choose Remove, and the game goes back
// to whatever manual sits with its ROMs. Nothing outside data\guides is written.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var iaBase = "https://archive.org"

const (
	guideMax      = 256 << 20           // the biggest guidebook fetched
	guideIndexFor = 30 * 24 * time.Hour // a pack's list of files is read again after this
	guideRetry    = 2 * time.Minute     // a pack that could not be read is left alone this long
	guideSessions = 4
	guideMaxCands = 40
)

// guidePack is one place on the Internet Archive that holds a system's manuals as PDFs
// named after the games.
type guidePack struct {
	item  string // the archive's item
	zip   string // a zip inside it that holds the PDFs; "" when they are loose files
	label string // shown under a result
}

func iaPack(item, label string) guidePack { return guidePack{item: item, label: label} }

// retrokit is the "Retro console, handheld, and computer game manuals library": one zip
// of PDFs per system, named after the no-intro and redump sets.
func retrokit(folder string) guidePack {
	return guidePack{item: "retrokit-manuals", zip: folder + "/" + folder + "-compressed.zip", label: "Retrokit manuals library"}
}

// guidePacks: the packs asked for each system, best first. A system with none still
// gets the archive's search. To add a pack, name its item here: any item whose PDFs are
// named after the games works, wherever in the item they sit.
var guidePacks = func() map[string][]guidePack {
	arcade := []guidePack{iaPack("mame0.211manualsfullset", "MAME manuals"), retrokit("arcade")}
	nes := []guidePack{iaPack("NESManuals", "NES Manuals"), retrokit("nes")}
	md := []guidePack{iaPack("SEGAGenesisMegaDriveManuals", "Genesis and Mega Drive Manuals"), retrokit("megadrive")}
	pce := []guidePack{iaPack("NECTurboGrafx-16Manuals", "TurboGrafx-16 Manuals"), retrokit("pcengine"), retrokit("pce-cd")}
	return map[string][]guidePack{
		"mame": arcade, "fbneo": arcade, "naomi": arcade, "atomiswave": arcade,
		"cps1":            append([]guidePack{iaPack("CapcomCPS-1Manuals", "Capcom CPS-1 Manuals")}, arcade...),
		"neogeo":          append([]guidePack{iaPack("SNKNeoGeoMVSManuals", "Neo-Geo MVS Manuals")}, arcade...),
		"nes":             nes,
		"nesh":            nes,
		"fds":             {retrokit("nes")},
		"snes":            {iaPack("SNESManuals", "SNES Manuals"), iaPack("snes_manual_archive", "SNES Manual Archive"), retrokit("snes")},
		"n64":             {iaPack("Nintendo64GameManuals", "Nintendo 64 Game Manuals"), retrokit("n64")},
		"gb":              {iaPack("NintendoGameBoyManuals", "Game Boy Manuals"), retrokit("gb")},
		"gbc":             {iaPack("NintendoGameBoyColorManuals", "Game Boy Color Manuals"), retrokit("gbc")},
		"gba":             {iaPack("NintendoGameBoyAdvanceManuals", "Game Boy Advance Manuals"), retrokit("gba")},
		"nds":             {iaPack("NintendoDSManuals", "Nintendo DS Manuals"), retrokit("nds")},
		"virtualboy":      {iaPack("NintendoVirtualBoyManuals", "Virtual Boy Manuals")},
		"gameandwatch":    {retrokit("mess")},
		"genesis":         md,
		"megadrive":       md,
		"megadrive-japan": md,
		"genh":            md,
		"mastersystem":    {iaPack("SEGAMasterSystemManuals", "Master System Manuals"), retrokit("mastersystem")},
		"gamegear":        {iaPack("SEGAGameGearManuals", "Game Gear Manuals"), retrokit("gamegear")},
		"sg-1000":         {retrokit("sg-1000")},
		"sega32x":         {iaPack("SEGA32XManuals_201812", "32X Manuals"), retrokit("sega32x")},
		"segacd":          {iaPack("SEGACDManuals", "Sega CD Manuals"), retrokit("segacd")},
		"dreamcast":       {iaPack("SEGADreamcastManuals_201812", "Dreamcast Manuals"), retrokit("dreamcast")},
		"psx":             {retrokit("psx")},
		"psp":             {retrokit("psp")},
		"pspminis":        {retrokit("psp")},
		"pcengine":        pce,
		"tg16":            pce,
		"sgfx":            {retrokit("supergrafx")},
		"neocd":           {retrokit("neogeocd")},
		"ngp":             {retrokit("ngp")},
		"ngpc":            {retrokit("ngpc")},
		"3do":             {iaPack("Panasonic3DOManuals", "3DO Manuals"), retrokit("3do")},
		"atari2600":       {iaPack("Atari2600Manuals_201812", "Atari 2600 Manuals"), retrokit("atari2600")},
		"atari5200":       {iaPack("Atari5200Manuals_201812", "Atari 5200 Manuals"), retrokit("atari5200")},
		"atari7800":       {retrokit("atari7800")},
		"atarilynx":       {iaPack("AtariLynxManuals_201812", "Atari Lynx Manuals"), retrokit("atarilynx")},
		"amiga":           {retrokit("amiga")},
		"amigacd32":       {iaPack("AmigaCD32Manuals", "Amiga CD32 Manuals"), retrokit("amiga")},
		"c64":             {retrokit("c64")},
		"amstradcpc":      {iaPack("AmstradCPCManuals_201812", "Amstrad CPC Manuals")},
		"amstradgx4000":   {iaPack("AmstradGX4000Manuals_201812", "Amstrad GX4000 Manuals")},
		"coleco":          {iaPack("ColecoVisionManuals_201812", "ColecoVision Manuals"), retrokit("coleco")},
		"intellivision":   {retrokit("intellivision")},
		"odyssey":         {iaPack("Magnavoxodyssey2Manuals", "Odyssey 2 Manuals"), retrokit("videopac")},
		"vectrex":         {retrokit("vectrex")},
	}
}()

func (a *App) guideRoot() string { return a.p("data", "guides") }

// guideFile is where a game's saved guidebook is kept. "" for a game with no file name
// to go by.
func (a *App) guideFile(g *Game) string {
	if isPC(g) || g.Path == "" {
		return ""
	}
	sys, name := artPlace(g)
	if sys == "" || name == "" {
		return ""
	}
	return filepath.Join(a.guideRoot(), sys, name+".pdf")
}

// ---------- asking the archive ----------

var guideHTTP = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 8 {
		return errors.New("too many redirects")
	}
	if !guideHostOK(req.URL) {
		return fmt.Errorf("the Internet Archive sent Jollycade to another site (%s)", req.URL.Host)
	}
	return nil
}}

// guideHostOK: the address is the archive's own, or one of its file servers. Nothing
// else is ever asked, whatever a listing or a redirect says.
func guideHostOK(u *url.URL) bool {
	base, err := url.Parse(iaBase)
	if err != nil || u == nil {
		return false
	}
	h, bh := strings.ToLower(u.Hostname()), strings.ToLower(base.Hostname())
	return u.Scheme == base.Scheme && u.Port() == base.Port() && (h == bh || strings.HasSuffix(h, "."+bh))
}

func guideGet(ctx context.Context, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	if !guideHostOK(req.URL) {
		return nil, errors.New("not an Internet Archive address")
	}
	req.Header.Set("User-Agent", "Jollycade/"+version)
	resp, err := guideHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return nil, errors.New("the Internet Archive does not give that one out")
		}
		return nil, fmt.Errorf("the Internet Archive answered HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

// iaPath escapes a file's path inside an item, a folder at a time.
func iaPath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

func (p guidePack) key() string {
	if p.zip == "" {
		return p.item
	}
	return p.item + "/" + p.zip
}

func (p guidePack) fileURL(name string) string {
	if p.zip == "" {
		return iaBase + "/download/" + url.PathEscape(p.item) + "/" + iaPath(name)
	}
	return iaBase + "/download/" + url.PathEscape(p.item) + "/" + iaPath(p.zip) + "/" + url.PathEscape(name)
}

// flexInt reads a number the archive writes as a string in some places and bare in others.
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	n, err := strconv.ParseInt(strings.Trim(string(b), `"`), 10, 64)
	if err == nil {
		*f = flexInt(n)
	}
	return nil // a size that cannot be read is no reason to refuse the file
}

type iaFile struct {
	Name   string  `json:"name"`
	Source string  `json:"source"`
	Size   flexInt `json:"size"`
}

func isPDFName(n string) bool { return strings.EqualFold(path.Ext(n), ".pdf") }

// iaFiles reads an item's list of files, one entry at a time: a pack's list runs to
// several megabytes, nearly all of it about files Jollycade has no use for.
func iaFiles(ctx context.Context, item string, each func(iaFile)) error {
	resp, err := guideGet(ctx, iaBase+"/metadata/"+url.PathEscape(item)+"/files")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(io.LimitReader(resp.Body, 96<<20))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return errors.New("the Internet Archive's list of files could not be read")
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return err
		}
		if k != "result" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return err
			}
			continue
		}
		if t, err := dec.Token(); err != nil || t != json.Delim('[') {
			return errors.New("the Internet Archive's list of files could not be read")
		}
		for dec.More() {
			var f iaFile
			if err := dec.Decode(&f); err != nil {
				return err
			}
			each(f)
		}
		return nil
	}
	return nil // an item with no files
}

var (
	reZipRowStart = regexp.MustCompile(`(?i)<tr\b`)
	reZipHref     = regexp.MustCompile(`(?i)href="[^"]*?\.zip/([^"]+)"`)
	reHTMLTag     = regexp.MustCompile(`<[^>]*>`)
)

// zipFiles reads the archive's listing of what is inside a zip: a table with a link, a
// date and a size for each file. The table's rows are not closed, so each runs from one
// row's start to the next.
func zipFiles(ctx context.Context, p guidePack) ([]guideFile, error) {
	resp, err := guideGet(ctx, iaBase+"/download/"+url.PathEscape(p.item)+"/"+iaPath(p.zip)+"/")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 48<<20))
	if err != nil {
		return nil, err
	}
	table := bytes.Contains(bytes.ToLower(b), []byte("<table"))
	if i := bytes.Index(bytes.ToLower(b), []byte("</table")); i >= 0 {
		b = b[:i] // what follows the table is not a row
	}
	var out []guideFile
	for _, row := range reZipRowStart.Split(string(b), -1) {
		m := reZipHref.FindStringSubmatch(row)
		if m == nil {
			continue
		}
		name, err := url.PathUnescape(m[1])
		if err != nil || !isPDFName(name) {
			continue
		}
		f := guideFile{Name: name}
		if cells := strings.Fields(reHTMLTag.ReplaceAllString(row, " ")); len(cells) > 0 {
			f.Size, _ = strconv.ParseInt(cells[len(cells)-1], 10, 64) // the last cell; 0 when it is not a number
		}
		out = append(out, f)
	}
	if len(out) == 0 && !table {
		return nil, errors.New("the Internet Archive's listing of the zip could not be read")
	}
	return out, nil
}

// ---------- a pack's index ----------

type guideFile struct {
	Name string `json:"n"` // the file's path inside the item or the zip
	Size int64  `json:"s,omitempty"`
}

type guideIndex struct {
	At    int64       `json:"at"`
	Files []guideFile `json:"files"`

	keys  map[string][]int32 // normKey of each file's title, to the files of that title
	words [][]string         // each file's title as guideWords, worked out once
}

// guideSlot is one pack's index while Jollycade runs. Its lock is held while the list is
// read, so two looks at the same system read it once.
type guideSlot struct {
	mu     sync.Mutex
	ix     *guideIndex
	failed time.Time
}

// guideTitle is a pack file's name as a title and its tags: "Super Metroid", "(USA)".
func guideTitle(name string) (title, tags string) {
	base := path.Base(name)
	return splitTitle(base[:len(base)-len(path.Ext(base))])
}

func (ix *guideIndex) build() {
	ix.keys = make(map[string][]int32, len(ix.Files))
	ix.words = make([][]string, len(ix.Files))
	for i, f := range ix.Files {
		t, _ := guideTitle(f.Name)
		if k := normKey(t); k != "" {
			ix.keys[k] = append(ix.keys[k], int32(i))
		}
		ix.words[i] = guideWords(t)
	}
}

func guideIndexName(p guidePack) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, p.key()) + ".json"
}

// guideIndexOf is a pack's list of PDFs: from memory, else from the copy on the disk when
// it is recent, else from the archive. An old copy is used when the archive cannot be
// reached.
func (a *App) guideIndexOf(ctx context.Context, p guidePack) (*guideIndex, error) {
	a.guideMu.Lock()
	if a.guideSlots == nil {
		a.guideSlots = map[string]*guideSlot{}
	}
	s := a.guideSlots[p.key()]
	if s == nil {
		s = &guideSlot{}
		a.guideSlots[p.key()] = s
	}
	a.guideMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ix != nil && time.Since(time.Unix(s.ix.At, 0)) < guideIndexFor {
		return s.ix, nil
	}
	file := filepath.Join(a.guideRoot(), "index", guideIndexName(p))
	var old *guideIndex
	if b, err := os.ReadFile(file); err == nil {
		var ix guideIndex
		if json.Unmarshal(b, &ix) == nil && ix.At > 0 {
			ix.build()
			old = &ix
			if time.Since(time.Unix(ix.At, 0)) < guideIndexFor {
				s.ix = old
				return old, nil
			}
		}
	}
	if time.Since(s.failed) < guideRetry {
		if old != nil {
			return old, nil
		}
		return nil, errors.New("the Internet Archive could not be reached a moment ago")
	}
	ix := &guideIndex{At: time.Now().Unix()}
	var err error
	if p.zip != "" {
		ix.Files, err = zipFiles(ctx, p)
	} else {
		err = iaFiles(ctx, p.item, func(f iaFile) {
			if f.Source == "original" && isPDFName(f.Name) {
				ix.Files = append(ix.Files, guideFile{Name: f.Name, Size: int64(f.Size)})
			}
		})
	}
	if err != nil {
		if ctx.Err() == nil { // the owner walking away is not the archive failing
			s.failed = time.Now()
			logf("guides: %s: %v", p.key(), err)
		}
		if old != nil {
			return old, nil
		}
		return nil, err
	}
	ix.build()
	s.ix = ix
	if b, err := json.Marshal(ix); err == nil {
		if err := writeFileAtomic(file, b); err != nil {
			logf("guides: %s: the list could not be kept: %v", p.key(), err)
		}
	}
	logf("guides: %s: %d manuals listed", p.key(), len(ix.Files))
	return ix, nil
}

// ---------- matching ----------

// guideWords is a title as a set of words, without the small words ROM sets move about.
func guideWords(s string) []string {
	words := strings.FieldsFunc(strings.ToLower(keyMarks.Replace(s)), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	out := words[:0]
	for _, w := range words {
		if w != "the" && w != "a" && w != "an" {
			out = append(out, w)
		}
	}
	sort.Strings(out)
	return out
}

// subsetOf: every word of a is a word of b. Both sorted.
func subsetOf(a, b []string) bool {
	j := 0
	for _, w := range a {
		for j < len(b) && b[j] < w {
			j++
		}
		if j == len(b) || b[j] != w {
			return false
		}
		j++
	}
	return true
}

// guideScore puts the copies of one manual in order: the game's own region first, then
// English ones, with Japanese ones last unless the game is.
func guideScore(fileTags, gameTags string) int {
	tok := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r < 'a' || r > 'z' }) {
			m[w] = true
		}
		return m
	}
	f, g := tok(fileTags), tok(gameTags)
	n := 0
	for _, r := range []string{"usa", "europe", "japan", "world"} {
		if f[r] && g[r] {
			n += 4
		}
	}
	if f["usa"] || f["world"] || f["en"] {
		n += 2
	}
	if f["europe"] || f["pal"] || f["uk"] {
		n++
	}
	if (f["japan"] || f["ja"] || f["jpn"]) && !g["japan"] {
		n -= 2
	}
	return n
}

// guideCand is one guidebook on offer.
type guideCand struct {
	Title  string // the file's or the item's own name: what the owner checks
	Source string
	Size   int64
	Near   bool   // not this game's name: a near one
	url    string // the PDF; "" for a search result until it is looked at
	item   string // a search result: the archive's item

	mu   sync.Mutex
	file string // the copy fetched to look at
}

// packCands are a pack's manuals for the game: those of its name, in the best order, or
// failing that a few whose names share its words. With words set, the owner typed them,
// and every file with all of them is listed.
func packCands(p guidePack, ix *guideIndex, g *Game, typed []string) []*guideCand {
	mk := func(i int32, near bool) *guideCand {
		f := ix.Files[i]
		base := path.Base(f.Name)
		return &guideCand{Title: base[:len(base)-len(path.Ext(base))], Source: p.label + ", Internet Archive", Size: f.Size, Near: near, url: p.fileURL(f.Name)}
	}
	var hit []int32
	if typed == nil {
		seen := map[int32]bool{}
		st, _ := splitTitle(stem(g.Path))
		for _, k := range []string{normKey(g.Title), normKey(st)} {
			for _, i := range ix.keys[k] {
				if k != "" && !seen[i] {
					seen[i] = true
					hit = append(hit, i)
				}
			}
		}
	}
	near := false
	if len(hit) == 0 { // the same words in another order, then names that share the words
		want := typed
		if want == nil {
			want = guideWords(g.Title)
		}
		if len(want) == 0 {
			return nil
		}
		var loose []int32
		for i, have := range ix.words {
			switch {
			case typed == nil && len(have) == len(want) && subsetOf(want, have):
				hit = append(hit, int32(i))
			case subsetOf(want, have), typed == nil && len(have) > 0 && subsetOf(have, want) && (len(have) > 1 || len(have[0]) > 4):
				loose = append(loose, int32(i))
			}
		}
		if len(hit) == 0 {
			hit, near = loose, typed == nil
			sort.SliceStable(hit, func(x, y int) bool { return len(ix.Files[hit[x]].Name) < len(ix.Files[hit[y]].Name) })
			if max := 8; len(hit) > max && typed == nil {
				hit = hit[:max]
			}
		}
	}
	if !near && len(hit) > 1 {
		score := make(map[int32]int, len(hit))
		for _, i := range hit {
			_, tags := guideTitle(ix.Files[i].Name)
			score[i] = guideScore(tags, g.Tags)
		}
		sort.SliceStable(hit, func(x, y int) bool { return score[hit[x]] > score[hit[y]] })
	}
	out := make([]*guideCand, 0, len(hit))
	for _, i := range hit {
		out = append(out, mk(i, near))
	}
	return out
}

var reGuideWord = regexp.MustCompile(`(?i)manual|instruction|booklet|guide|handbook|anleitung|spieleberater|instrucciones|notice|strategy|hint|walkthrough`)

// iaTitle reads a title the archive writes as one string, or as a list of them.
func iaTitle(b json.RawMessage) string {
	var s string
	if json.Unmarshal(b, &s) == nil {
		return s
	}
	var l []string
	if json.Unmarshal(b, &l) == nil && len(l) > 0 {
		return l[0]
	}
	return ""
}

// searchCands asks the archive's search for texts with these words in the title. Booklets
// and guides come first, then whatever else has the name, most downloaded first.
func searchCands(ctx context.Context, words []string, skip map[string]bool) ([]*guideCand, error) {
	if len(words) == 0 {
		return nil, nil
	}
	if len(words) > 8 {
		words = words[:8]
	}
	// texts with the words in the title, leaving out books the archive only lends
	q := "title:(" + strings.Join(words, " ") + ") AND mediatype:texts AND NOT collection:(inlibrary OR printdisabled)"
	resp, err := guideGet(ctx, iaBase+"/advancedsearch.php?q="+url.QueryEscape(q)+"&fl%5B%5D=identifier,title,downloads&sort%5B%5D=downloads+desc&rows=30&output=json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var r struct {
		Response struct {
			Docs []struct {
				Identifier string          `json:"identifier"`
				Title      json.RawMessage `json:"title"`
			} `json:"docs"`
		} `json:"response"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r); err != nil {
		return nil, err
	}
	var out []*guideCand
	for _, d := range r.Response.Docs {
		if t := iaTitle(d.Title); d.Identifier != "" && t != "" && !skip[d.Identifier] {
			out = append(out, &guideCand{Title: t, Source: "Internet Archive", item: d.Identifier})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return reGuideWord.MatchString(out[i].Title) && !reGuideWord.MatchString(out[j].Title)
	})
	if len(out) > 12 {
		out = out[:12]
	}
	return out, nil
}

// searchWords are a title's words in the order written, for the archive's search.
func searchWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(keyMarks.Replace(s)), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
}

// guideCands is everything on offer for the game, or for the words the owner typed.
// notes say, in the owner's words, what could not be asked.
func (a *App) guideCands(ctx context.Context, g *Game, typed string) (cands []*guideCand, notes []string) {
	var words []string // nil: go by the game's name
	if strings.TrimSpace(typed) != "" {
		words = guideWords(typed)
	}
	packs := guidePacks[g.Sys]
	byPack := make([][]*guideCand, len(packs))
	var found []*guideCand
	var failed atomic.Bool
	var wg sync.WaitGroup
	for i, p := range packs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ix, err := a.guideIndexOf(ctx, p)
			if err != nil {
				failed.Store(true)
				return
			}
			byPack[i] = packCands(p, ix, g, words)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		skip := map[string]bool{}
		for _, ps := range guidePacks {
			for _, p := range ps {
				skip[p.item] = true
			}
		}
		title := g.Title
		if words != nil {
			title = typed
		}
		sw := searchWords(title)
		out, err := searchCands(ctx, sw, skip)
		if head, _, cut := strings.Cut(title, " - "); err == nil && len(out) == 0 && cut && words == nil {
			out, err = searchCands(ctx, searchWords(head), skip) // nothing under the whole name: the name without its subtitle
			for _, c := range out {
				c.Near = true
			}
		}
		if err != nil {
			if ctx.Err() == nil {
				logf("guides: search: %v", err)
			}
			failed.Store(true)
			return
		}
		found = out
	}()
	wg.Wait()
	var near []*guideCand
	for _, cs := range byPack {
		for _, c := range cs {
			if c.Near {
				near = append(near, c)
			} else {
				cands = append(cands, c)
			}
		}
	}
	cands = append(append(cands, found...), near...)
	if len(cands) > guideMaxCands {
		cands = cands[:guideMaxCands]
	}
	if failed.Load() {
		notes = append(notes, "The Internet Archive did not answer for everything.")
	}
	if len(cands) == 0 && !failed.Load() {
		notes = append(notes, "Nothing found. Search Other Words tries a different name.")
	}
	for _, c := range cands {
		if c.Near {
			notes = append(notes, "Some of these go by another name: check the name of each.")
			break
		}
	}
	return
}

// resolve finds a search result's PDF: the item's own scan when it has one, else the PDF
// the archive made from its pages.
func (c *guideCand) resolve(ctx context.Context) error {
	if c.url != "" {
		return nil
	}
	var best iaFile
	bestOrig := false
	err := iaFiles(ctx, c.item, func(f iaFile) {
		if !isPDFName(f.Name) {
			return
		}
		orig := f.Source == "original"
		if best.Name == "" || orig && !bestOrig || orig == bestOrig && f.Size > best.Size {
			best, bestOrig = f, orig
		}
	})
	if err != nil {
		return err
	}
	if best.Name == "" {
		return errors.New("that one has no PDF to read")
	}
	c.url, c.Size = iaBase+"/download/"+url.PathEscape(c.item)+"/"+iaPath(best.Name), int64(best.Size)
	return nil
}

// ---------- looking and saving ----------

type guideSession struct {
	id    string
	typed string
	cands []*guideCand
	notes []string
}

func (a *App) guideSessionFor(id string) *guideSession {
	a.guideMu.Lock()
	defer a.guideMu.Unlock()
	for _, s := range a.guideSess {
		if s.id == id {
			return s
		}
	}
	return nil
}

// setGuideSession keeps the list a page is working from, and clears away the copies
// fetched for lists no page can ask about any more.
func (a *App) setGuideSession(s *guideSession) {
	a.guideMu.Lock()
	var gone []*guideSession
	keep := a.guideSess[:0:0]
	for _, old := range a.guideSess {
		if old.id == s.id {
			gone = append(gone, old)
		} else {
			keep = append(keep, old)
		}
	}
	keep = append(keep, s)
	if len(keep) > guideSessions {
		gone = append(gone, keep[:len(keep)-guideSessions]...)
		keep = keep[len(keep)-guideSessions:]
	}
	a.guideSess = keep
	a.guideMu.Unlock()
	for _, old := range gone {
		for _, c := range old.cands {
			if !c.mu.TryLock() { // still being fetched: the next start clears it
				continue
			}
			if c.file != "" {
				os.Remove(c.file) // Jollycade's own copy, made to be looked at
				c.file = ""
			}
			c.mu.Unlock()
		}
	}
}

func (a *App) guideLookDir() string { return filepath.Join(a.guideRoot(), "look") }

// isPDF: the file says it is a PDF where a PDF says so, in its first kilobyte.
func isPDF(head []byte) bool {
	if len(head) > 1024 {
		head = head[:1024]
	}
	return bytes.Contains(head, []byte("%PDF-"))
}

// progressWriter tells the page how a download is going, a few times a second.
type progressWriter struct {
	w    io.Writer
	got  int64
	last time.Time
	tell func(got int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.got += int64(n)
	if time.Since(p.last) > 250*time.Millisecond {
		p.last = time.Now()
		p.tell(p.got)
	}
	return n, err
}

// look brings a candidate here to be read: its PDF, in the look folder. Done once for
// each; Save copies the same file.
func (a *App) guideLook(ctx context.Context, g *Game, n int, c *guideCand) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.file != "" && exists(c.file) {
		return c.file, nil
	}
	a.guideOnce.Do(func() { os.RemoveAll(a.guideLookDir()) }) // what an earlier run fetched to look at
	if err := c.resolve(ctx); err != nil {
		return "", err
	}
	if c.Size > guideMax {
		return "", fmt.Errorf("that one is %d MB, more than Jollycade fetches", c.Size>>20)
	}
	resp, err := guideGet(ctx, c.url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.ContentLength > guideMax {
		return "", fmt.Errorf("that one is %d MB, more than Jollycade fetches", resp.ContentLength>>20)
	}
	if err := os.MkdirAll(a.guideLookDir(), 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(a.guideLookDir(), strconv.FormatUint(a.guideSeq.Add(1), 10)+".pdf")
	f, err := os.Create(dst + ".part")
	if err != nil {
		return "", err
	}
	size := c.Size
	if resp.ContentLength > 0 {
		size = resp.ContentLength
	}
	pw := &progressWriter{w: f, last: time.Now(), tell: func(got int64) {
		a.emit("guide", map[string]any{"id": g.ID, "n": n, "got": got, "size": size})
	}}
	got, err := io.Copy(pw, io.LimitReader(resp.Body, guideMax+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && got > guideMax {
		err = errors.New("that one is bigger than Jollycade fetches")
	}
	if err == nil {
		head := make([]byte, 1024)
		if hf, herr := os.Open(dst + ".part"); herr == nil {
			k, _ := io.ReadFull(hf, head)
			hf.Close()
			head = head[:k]
		}
		if !isPDF(head) {
			err = errors.New("what the Internet Archive sent is not a PDF")
		}
	}
	if err == nil {
		err = os.Rename(dst+".part", dst)
	}
	if err != nil {
		os.Remove(dst + ".part")
		return "", err
	}
	c.file, c.Size = dst, got
	return dst, nil
}

// copyFileAtomic copies a file into place without holding it in memory: the copy is
// written beside the destination and renamed over it.
func copyFileAtomic(dst, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst + ".part")
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(dst+".part", dst)
	}
	if err != nil {
		os.Remove(dst + ".part")
	}
	return err
}

func (a *App) guideList(s *guideSession) map[string]any {
	type row struct {
		N      int    `json:"n"`
		Title  string `json:"title"`
		Source string `json:"source"`
		Size   int64  `json:"size,omitempty"`
		Near   bool   `json:"near,omitempty"`
	}
	rows := make([]row, len(s.cands))
	for i, c := range s.cands {
		rows[i] = row{N: i, Title: c.Title, Source: c.Source, Size: c.Size, Near: c.Near}
	}
	return map[string]any{"ok": true, "id": s.id, "cands": rows, "notes": s.notes, "typed": s.typed}
}

// hGuide serves a game's guidebook finder:
//
//	?id=G&find=1[&q=words]   what the Internet Archive has, by the game's name or the words
//	?id=G&get=N              fetch candidate N to look at
//	?id=G&save=N             keep candidate N as the game's guidebook
//	?id=G&remove=1           take the saved guidebook away
func (a *App) hGuide(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	fail := func(msg string) { writeJSON(w, map[string]any{"ok": false, "error": msg}) }
	a.mu.RLock()
	g := a.byID[q.Get("id")]
	a.mu.RUnlock()
	if g == nil || a.guideFile(g) == "" {
		fail("Guidebooks can be kept for ROM games only.")
		return
	}
	s := a.guideSessionFor(g.ID)
	cand := func(v string) (int, *guideCand) {
		n, err := strconv.Atoi(v)
		if err != nil || s == nil || n < 0 || n >= len(s.cands) {
			return 0, nil
		}
		return n, s.cands[n]
	}
	switch {
	case q.Get("find") == "1":
		typed := strings.TrimSpace(q.Get("q"))
		if len(typed) > 80 {
			typed = typed[:80]
		}
		if s == nil || s.typed != typed || q.Get("again") == "1" {
			ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
			cands, notes := a.guideCands(ctx, g, typed)
			cancel()
			if r.Context().Err() != nil {
				return // the page went away
			}
			s = &guideSession{id: g.ID, typed: typed, cands: cands, notes: notes}
			a.setGuideSession(s)
			logf("guides: %s: %d found", g.Title, len(cands))
		}
		writeJSON(w, a.guideList(s))
	case q.Get("get") != "":
		n, c := cand(q.Get("get"))
		if c == nil {
			fail("That list is out of date. Open Guidebook again.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
		defer cancel()
		if _, err := a.guideLook(ctx, g, n, c); err != nil {
			if r.Context().Err() == nil {
				logf("guides: %s: %s: %v", g.Title, c.Title, err)
			}
			fail("That one could not be fetched: " + err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true, "size": c.Size})
	case q.Get("save") != "":
		n, c := cand(q.Get("save"))
		if c == nil {
			fail("That list is out of date. Open Guidebook again.")
			return
		}
		src, err := a.guideLook(r.Context(), g, n, c)
		if err == nil {
			err = copyFileAtomic(a.guideFile(g), src)
		}
		if err != nil {
			logf("guides: %s: %v", g.Title, err)
			fail("That could not be saved: " + err.Error())
			return
		}
		logf("guides: %s: saved %q from %s", g.Title, c.Title, c.Source)
		writeJSON(w, map[string]any{"ok": true})
	case q.Get("remove") == "1":
		if err := os.Remove(a.guideFile(g)); err != nil && !errors.Is(err, os.ErrNotExist) {
			fail("That could not be removed: " + err.Error())
			return
		}
		logf("guides: %s: saved guidebook removed", g.Title)
		writeJSON(w, map[string]any{"ok": true})
	default:
		fail("Nothing asked.")
	}
}

// hGuideLook serves a fetched candidate to the page's reader: /guide?id=G&n=N.
func (a *App) hGuideLook(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s := a.guideSessionFor(q.Get("id"))
	n, err := strconv.Atoi(q.Get("n"))
	if s == nil || err != nil || n < 0 || n >= len(s.cands) {
		http.NotFound(w, r)
		return
	}
	c := s.cands[n]
	c.mu.Lock()
	file := c.file
	c.mu.Unlock()
	if file == "" || !within(a.guideLookDir(), file) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, file)
}
