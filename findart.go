package main

// Find Missing Art: looks up the games that have no marquee or tile picture of their
// own on SteamGridDB (steamgriddb.com), with the owner's own API key, and builds what
// is missing. Found art is kept in data\art\found, laid out like the art folder, and
// only fills gaps: every other source wins over it, and nothing is ever replaced or
// deleted. The marquee recipe follows the Polycade community art downloader: the
// SteamGridDB hero picture closest to the marquee's shape, cut to 1920x360, with the
// game's logo over it; with no hero, the logo alone on black.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png" // decodes SteamGridDB's PNGs
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// maxArtPixels is the largest picture Find Missing Art will open. SteamGridDB's widest
// heroes are 3840x1240; a file can claim any size in its first bytes, and opening it
// takes four bytes of memory for every pixel it claims.
const maxArtPixels = 6000 * 4000

const (
	sgdbKeyFile  = "steamgriddb-key.txt" // in the Jollycade folder: the owner's API key, nothing else
	marqueeW     = 1920
	marqueeH     = 360
	foundMissFor = 30 * 24 * time.Hour // a game SteamGridDB had nothing for is asked about again after this
)

var (
	sgdbBase = "https://www.steamgriddb.com/api/v2/"
	sgdbGap  = 300 * time.Millisecond // between requests: one owner's key, used gently
)

// foundRoot is where found art lives, laid out like the art folder (see artfolder.go).
func (a *App) foundRoot() string { return a.p("data", "art", "found") }

// sgdbKey reads the owner's key, "" when there is none.
func (a *App) sgdbKey() string {
	for _, name := range sgdbKeyFiles {
		if b, err := os.ReadFile(a.p(name)); err == nil {
			if k := cleanKey(string(b)); k != "" {
				return k
			}
		}
	}
	return ""
}

// sgdbKeyFiles are the names the key file is looked for under, the documented one first.
// The second is that name with its hyphen left out: on the cabinet the name used to be
// shown in a sentence that wrapped right at the hyphen, and it read as a line break.
var sgdbKeyFiles = []string{sgdbKeyFile, "steamgriddbkey.txt"}

// cleanKey is a key as pasted or saved, without what tends to come along with it: a
// byte-order mark from Notepad, spaces, line ends, quotes.
func cleanKey(k string) string {
	return strings.Trim(strings.TrimSpace(strings.TrimPrefix(k, "\ufeff")), "\"'` \t\r\n")
}

// plausibleKey: letters and digits only, and neither a stray word nor a pasted page.
// SteamGridDB's keys are 32 of them.
func plausibleKey(k string) bool {
	if len(k) < 16 || len(k) > 128 {
		return false
	}
	for _, c := range k {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

// checkKey asks SteamGridDB one small question with the key. errSGDBKey: it was refused.
// Any other error: the answer is not known (no network, SteamGridDB down).
func checkKey(key string) error {
	c := &sgdbClient{key: key, cl: http.Client{Timeout: 15 * time.Second}}
	var r struct {
		Success bool `json:"success"`
	}
	if err := c.get("search/autocomplete/pac-man", &r); err != nil {
		return err
	}
	if !r.Success { // get lets a 404 pass as "nothing there", which says nothing about the key
		return errors.New("SteamGridDB gave no answer about the key")
	}
	return nil
}

// hFindArtKey saves a key entered in Settings > Games > SteamGridDB Key, as the file a
// hand-made key lives in. Only a key SteamGridDB accepts is saved, so a mistyped one is
// found out here and not at the start of a lookup. The key comes in the body of a POST,
// never in an address, and is not logged.
func (a *App) hFindArtKey(w http.ResponseWriter, r *http.Request) {
	fail := func(msg string) { writeJSON(w, map[string]any{"ok": false, "error": msg}) }
	if r.Method != http.MethodPost {
		fail("The key is sent, not asked for.")
		return
	}
	var in struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
		fail("That did not arrive as a key.")
		return
	}
	key := cleanKey(in.Key)
	if !plausibleKey(key) {
		fail("That does not look like a SteamGridDB key. It is 32 letters and digits, with nothing else.")
		return
	}
	switch err := checkKey(key); {
	case errors.Is(err, errSGDBKey):
		fail("SteamGridDB did not accept that key. Check it against Preferences, API on steamgriddb.com.")
		return
	case err != nil:
		logf("findart: could not check a key: %v", err)
		fail("Could not reach SteamGridDB to check the key, so it was not saved. Try again when the cabinet is online.")
		return
	}
	if err := writeFileAtomic(a.p(sgdbKeyFile), []byte(key+"\r\n")); err != nil {
		fail("The key was accepted but could not be saved: " + err.Error())
		return
	}
	logf("findart: a SteamGridDB key was checked and saved")
	writeJSON(w, map[string]any{"ok": true})
}

// needsMarquee: the game shows no marquee, or only its logo or tile picture in place of one.
// Polycade's own stand-in is its logo, else its tile picture (see applyPolycadeMeta), and
// the Art Folder or ROM media may since have given the game a different tile picture.
func needsMarquee(g *Game) bool {
	if g.Marquee == "" || g.Marquee == g.Image {
		return true
	}
	if pm := polycadeMetaFor(g.Path); pm != nil && pm.Marquee == "" && (g.Marquee == pm.Logo || pm.Logo == "" && g.Marquee == pm.Image) {
		return true
	}
	return false
}

// coverFile is where Download Box Art keeps a ROM game's cover (see artCache).
func (a *App) coverFile(g *Game) string { return a.p("data", "art", g.Sys, gameID(g.Path)+".png") }

// pictureWanted: the game has no tile picture, and Download Box Art has not got one
// and will not try for it. With box art on, a console game is left to it until its
// cover is known to be missing, and only while fetchArt still honours that miss, so the
// two never fetch a picture for the same game. cover: box art has downloaded one;
// coverMissed: it found none less than artMissFor ago.
func pictureWanted(g *Game, boxArt, cover, coverMissed bool) bool {
	if g.Image != "" || cover {
		return false
	}
	return !(boxArt && thumbSys[g.Sys] != "" && !coverMissed)
}

// needsPicture is pictureWanted for one game, asking the disk.
func (a *App) needsPicture(g *Game, boxArt bool) bool {
	if g.Image != "" {
		return false
	}
	p := a.coverFile(g)
	return pictureWanted(g, boxArt, exists(p), missedWithin(p, artMissFor))
}

func (a *App) boxArtOn() bool {
	a.stMu.Lock()
	defer a.stMu.Unlock()
	return a.st.Art
}

// missFile is the marker for a game SteamGridDB had nothing for, without its ".none".
// kind is "marquee" or "picture", or "artcade" for a game Artcade had nothing more for. Markers are kept in a folder of their own, beside the
// folders the scan lists: a miss changes nothing the scan reads, so it must not make
// the next start scan the whole system again.
func (a *App) missFile(sys, name, kind string) string {
	return filepath.Join(a.missDir(sys), name+"."+kind)
}
func (a *App) missDir(sys string) string { return filepath.Join(a.foundRoot(), sys, "missed") }

// artNote is what one listing of a folder says about one game: for a folder of covers,
// that the cover is there (have) and when box art last found none (missA); for a folder
// of misses, when SteamGridDB last had no marquee (missA) and no picture (missB), and
// when Artcade last had nothing more (missC).
type artNote struct {
	have                bool
	missA, missB, missC time.Time
}

// listNotes lists a folder once and sorts its files by game: a file named
// <game><sufHave> is the art itself, <game><sufA>, <game><sufB> and <game><sufC> are
// miss markers.
func listNotes(dir, sufHave, sufA, sufB, sufC string) map[string]artNote {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	m := make(map[string]artNote, len(ents))
	when := func(e os.DirEntry) time.Time { // on Windows the listing already carries it
		if info, err := e.Info(); err == nil {
			return info.ModTime()
		}
		return time.Time{}
	}
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		// the longer suffixes first: a cover's miss marker ends in the cover's own name
		if g, ok := strings.CutSuffix(name, sufA); ok && sufA != "" {
			n := m[g]
			n.missA = when(e)
			m[g] = n
		} else if g, ok := strings.CutSuffix(name, sufB); ok && sufB != "" {
			n := m[g]
			n.missB = when(e)
			m[g] = n
		} else if g, ok := strings.CutSuffix(name, sufC); ok && sufC != "" {
			n := m[g]
			n.missC = when(e)
			m[g] = n
		} else if g, ok := strings.CutSuffix(name, sufHave); ok && sufHave != "" {
			n := m[g]
			n.have = true
			m[g] = n
		}
	}
	return m
}

// artWants lists what Find Missing Art would look up now: ROM games only, since store
// games bring their own pictures, and not what SteamGridDB had nothing for in the last
// 30 days. With Artcade on, a game Artcade has not been asked about lately counts too,
// and bezels, which only come from Artcade, count as well.
//
// Settings > Games asks this every time it is shown, so it has to stay quick with a
// big library. Asked of the disk one game at a time it was two to four lookups, and a
// handful of file names built, for every game without art; here each system's cover
// folder and its folder of misses are listed once (BenchmarkFindArtStatus60k), and
// TestArtWantsMatchesTheDisk holds the answer to what the disk says game by game.
func (a *App) artWants() (marquees, images, bezels int, games []*Game) {
	boxArt, artcade := a.boxArtOn(), a.artcadeOn()
	// SteamGridDB is a source when there is a key; with Artcade off it is the only one,
	// so the count says what a key would look up
	sgdb := !artcade || a.sgdbKey() != ""
	var bezelWanted func(*Game) bool
	if artcade {
		bezelWanted = a.bezelFinder()
	}
	a.mu.RLock()
	all := a.games // never changed in place: a scan puts a new list in its place
	a.mu.RUnlock()
	covers, missed := map[string]map[string]artNote{}, map[string]map[string]artNote{}
	now := time.Now()
	lately := func(at time.Time, age time.Duration) bool { return !at.IsZero() && now.Sub(at) < age }
	for _, g := range all {
		if g.Hidden || isPC(g) {
			continue
		}
		m, i, b := needsMarquee(g), false, artcade && bezelWanted(g)
		if g.Image == "" {
			c, ok := covers[g.Sys]
			if !ok {
				c = listNotes(a.p("data", "art", g.Sys), ".png", ".png.none", "", "") // as coverFile names them
				covers[g.Sys] = c
			}
			var n artNote
			if len(c) > 0 {
				n = c[gameID(g.Path)]
			}
			i = pictureWanted(g, boxArt, n.have, lately(n.missA, artMissFor))
		}
		if m || i || b {
			sys, name := artPlace(g)
			ms, ok := missed[sys]
			if !ok {
				ms = listNotes(a.missDir(sys), "", ".marquee.none", ".picture.none", ".artcade.none") // as missFile names them
				missed[sys] = ms
			}
			var n artNote
			if len(ms) > 0 {
				n = ms[name]
			}
			ac := artcade && !lately(n.missC, foundMissFor) // Artcade still to be asked
			m = m && (sgdb && !lately(n.missA, foundMissFor) || ac)
			i = i && (sgdb && !lately(n.missB, foundMissFor) || ac)
			b = b && ac
		}
		if m {
			marquees++
		}
		if i {
			images++
		}
		if b {
			bezels++
		}
		if m || i || b {
			games = append(games, g)
		}
	}
	return
}

// ---------- SteamGridDB ----------

var errSGDBKey = errors.New("SteamGridDB did not accept the key")

type sgdbClient struct {
	key  string
	cl   http.Client
	last time.Time
	// One run's memory of what it has just looked up. A library holds many versions of a
	// game under one title, next to each other in the list: without this each version asked
	// SteamGridDB the same questions and built the same marquee again. On the first real run
	// over 61,000 files, 970 marquees were made for 448 titles.
	ids  map[string]int   // title and year -> SteamGridDB's game, 0 for none
	arts map[int]*sgdbArt // by SteamGridDB game
	seen []int            // the games in arts, oldest first
}

// sgdbArt is what SteamGridDB had for one of its games, as it would be saved.
type sgdbArt struct {
	marqueeAsked, imageAsked bool
	marquee                  []byte // a finished JPEG; nil when there is none
	marqueeNote              string // for the log
	image                    []byte
	imageExt                 string
}

const sgdbRemember = 48 // games: versions of one title sit together, so a short memory is enough

func (c *sgdbClient) artOf(id int) *sgdbArt {
	if a := c.arts[id]; a != nil {
		return a
	}
	if c.arts == nil {
		c.arts = map[int]*sgdbArt{}
	}
	if len(c.seen) >= sgdbRemember {
		delete(c.arts, c.seen[0])
		c.seen = c.seen[1:]
	}
	a := &sgdbArt{}
	c.arts[id], c.seen = a, append(c.seen, id)
	return a
}

// gameID is findGame, remembered for the run.
func (c *sgdbClient) gameID(title string, year int) (int, error) {
	k := sgdbNorm(title) + "|" + strconv.Itoa(year)
	if id, ok := c.ids[k]; ok {
		return id, nil
	}
	id, err := c.findGame(title, year)
	if err != nil {
		return 0, err
	}
	if c.ids == nil || len(c.ids) > 4*sgdbRemember {
		c.ids = map[string]int{}
	}
	c.ids[k] = id
	return id, nil
}

// errBadPicture: the file came down but is no use (damaged, too big, not a picture).
// Asking again gets the same file, so the next candidate is tried instead.
var errBadPicture = errors.New("unusable picture")

type sgdbImage struct {
	URL    string `json:"url"`
	Thumb  string `json:"thumb"` // a small copy, for Choose Art's previews
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Mime   string `json:"mime"`
}

func (c *sgdbClient) get(path string, out any) error {
	if d := sgdbGap - time.Since(c.last); d > 0 {
		time.Sleep(d)
	}
	for try := 0; ; try++ {
		c.last = time.Now()
		req, err := http.NewRequest("GET", sgdbBase+path, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.key)
		req.Header.Set("User-Agent", "Jollycade/"+version)
		resp, err := c.cl.Do(req)
		if err != nil {
			return err
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		switch {
		case resp.StatusCode == 401 || resp.StatusCode == 403:
			return errSGDBKey
		case resp.StatusCode == 404:
			return nil // no such game, or nothing of that kind: out stays empty
		case resp.StatusCode == 429 && try == 0:
			time.Sleep(10 * sgdbGap)
			continue
		case resp.StatusCode != 200:
			return fmt.Errorf("SteamGridDB answered HTTP %d", resp.StatusCode)
		case err != nil:
			return err
		}
		return json.Unmarshal(b, out)
	}
}

// pictures asks for the still PNG and JPEG pictures of one kind (heroes, logos, grids).
func (c *sgdbClient) pictures(kind string, id int) ([]sgdbImage, error) {
	var r struct {
		Data []sgdbImage `json:"data"`
	}
	mimes := "image/png,image/jpeg"
	if kind == "logos" {
		mimes = "image/png" // logos come as PNG or WebP only, and asking for JPEG is refused
	}
	err := c.get(fmt.Sprintf("%s/game/%d?types=static&nsfw=false&humor=false&mimes=%s", kind, id, url.QueryEscape(mimes)), &r)
	return r.Data, err
}

// sgdbNorm keeps letters and digits only, lower case, for comparing titles.
func sgdbNorm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// findGame looks the title up and returns the SteamGridDB game id, 0 when there is no
// good match. Wrong art is worse than none, so only the same name counts (letters and
// digits compared), tried whole and then without its subtitle. With the year known, a
// game released within three years of it comes first, then one with no release date,
// then a store re-release from later; one from another time and no store is another
// game of the same name and is not taken.
func (c *sgdbClient) findGame(title string, year int) (int, error) {
	best := 0
	err := c.sameNameEach(title, func(ms []sgdbMatch) bool {
		bestD := math.MaxInt
		for _, d := range ms {
			gap := 0 // no year for the game: nothing to tell them apart by, so the first
			if year > 0 {
				gap = 4 // no release date: taken only when none is near the year
				if d.Year > 0 {
					switch {
					case d.Year >= year-3 && d.Year <= year+3:
						gap = max(d.Year-year, year-d.Year)
					case d.Year > year && d.Store:
						gap = 5 // sold in a store years later: a re-release of the old game, taken last
					default:
						continue // another game of the same name
					}
				}
			}
			if gap < bestD {
				best, bestD = d.ID, gap
			}
		}
		return best != 0
	})
	return best, err
}

// sgdbMatch is one of SteamGridDB's games whose name is exactly the title asked for.
type sgdbMatch struct {
	ID    int
	Name  string
	Year  int  // of its release; 0 when SteamGridDB gives none, as for many old games
	Store bool // sold in a store such as Steam
}

// sgdbWords is a title as its words in a fixed order, for telling that two titles are
// the same words put differently: ROM sets file "GoldenEye 007" as "007 - GoldenEye".
func sgdbWords(s string) string {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	sort.Strings(words)
	return strings.Join(words, " ")
}

// search is SteamGridDB's own search for a few words: its results, best first, whatever
// their names.
func (c *sgdbClient) search(q string) ([]sgdbMatch, error) {
	var r struct {
		Data []struct {
			ID      int      `json:"id"`
			Name    string   `json:"name"`
			Release int64    `json:"release_date"` // Unix time; missing for many old games
			Types   []string `json:"types"`        // the stores that sell it, such as steam
		} `json:"data"`
	}
	if err := c.get("search/autocomplete/"+url.PathEscape(q), &r); err != nil {
		return nil, err
	}
	out := make([]sgdbMatch, 0, len(r.Data))
	for _, d := range r.Data {
		m := sgdbMatch{ID: d.ID, Name: d.Name, Store: len(d.Types) > 0}
		if d.Release > 0 {
			m.Year = time.Unix(d.Release, 0).UTC().Year()
		}
		out = append(out, m)
	}
	return out, nil
}

// nearName is for a title with no game of its name: what SteamGridDB's search offers for
// it, at most n, under whatever names. Only Choose Art uses it, where the owner sees the
// names and the art and decides; Find Missing Art never takes a game on a near name.
// The title is tried whole, then its parts the other way round, then its longest part.
func (c *sgdbClient) nearName(title string, n int) ([]sgdbMatch, error) {
	queries := []string{title}
	for _, sep := range []string{" - ", ": ", " / ", "  "} {
		if i := strings.Index(title, sep); i > 0 {
			a, b := strings.TrimSpace(title[:i]), strings.TrimSpace(title[i+len(sep):])
			queries = append(queries, b+" "+a)
			if len(b) > len(a) {
				a = b
			}
			queries = append(queries, a)
			break
		}
	}
	tried := map[string]bool{}
	for _, q := range queries {
		if nq := sgdbNorm(q); len(nq) < 3 || tried[nq] {
			continue
		} else {
			tried[nq] = true
		}
		ms, err := c.search(q)
		if err != nil {
			return nil, err
		}
		if len(ms) > n {
			ms = ms[:n]
		}
		if len(ms) > 0 {
			return ms, nil
		}
	}
	return nil, nil
}

// sameName is the first set of games sameNameEach finds: all that share the title's name,
// whatever their year. Choose Art shows the owner art from each.
func (c *sgdbClient) sameName(title string) (out []sgdbMatch, err error) {
	err = c.sameNameEach(title, func(ms []sgdbMatch) bool { out = ms; return true })
	return
}

// sameNameEach asks SteamGridDB for the games named exactly as the title, in the order it
// lists them, and hands them to take. A name made of the same words in another order
// counts when none is exactly the same ("007 - GoldenEye" is "GoldenEye 007"). When take does not want them, the title's first
// part is asked about ("Contra - Hard Corps" as "Contra"). Which of them is the game is
// take's to say: findGame goes by the year.
func (c *sgdbClient) sameNameEach(title string, take func([]sgdbMatch) bool) error {
	queries := []string{title}
	for _, sep := range []string{" - ", ": ", " / ", "  "} { // Polycade's titles have two spaces where a slash was
		if i := strings.Index(title, sep); i > 0 {
			queries = append(queries, title[:i])
		}
	}
	tried := map[string]bool{}
	for _, q := range queries {
		q = strings.TrimSpace(q)
		nq := sgdbNorm(q)
		if len(nq) < 3 || tried[nq] {
			continue
		}
		tried[nq] = true
		found, err := c.search(q)
		if err != nil {
			return err
		}
		// the same name; failing that, the same words in another order
		var out []sgdbMatch
		for _, d := range found {
			if sgdbNorm(d.Name) == nq {
				out = append(out, d)
			}
		}
		if wq := sgdbWords(q); len(out) == 0 && strings.Contains(wq, " ") {
			for _, d := range found {
				if sgdbWords(d.Name) == wq {
					out = append(out, d)
				}
			}
		}
		if len(out) > 0 && take(out) {
			return nil
		}
	}
	return nil
}

// closestTo picks the picture whose shape is nearest the ratio, the larger of two
// equally near. Pictures narrower than min are skipped.
func closestTo(pics []sgdbImage, ratio, min float64) *sgdbImage {
	var best *sgdbImage
	bestD, bestA := math.Inf(1), 0
	for i := range pics {
		p := &pics[i]
		if p.URL == "" || p.Width <= 0 || p.Height <= 0 || p.Width*p.Height > maxArtPixels {
			continue
		}
		r := float64(p.Width) / float64(p.Height)
		if min > 0 && r < min {
			continue
		}
		d, area := math.Abs(r-ratio), p.Width*p.Height
		if best == nil || d < bestD || (d == bestD && area > bestA) {
			best, bestD, bestA = p, d, area
		}
	}
	return best
}

func (c *sgdbClient) download(u string) (image.Image, []byte, string, error) {
	if d := sgdbGap - time.Since(c.last); d > 0 {
		time.Sleep(d)
	}
	c.last = time.Now()
	// 32 MB: SteamGridDB's largest heroes are PNGs of 10 MB and more, which the 8 MB that
	// box art covers get cut off part way
	b, code, err := getArtMax(context.Background(), &c.cl, u, 32<<20)
	if err != nil {
		if errors.Is(err, errArtTooBig) || errors.Is(err, errNotPicture) || code == 404 { // it answered, and what it sent is no use
			return nil, nil, "", fmt.Errorf("%w: %v", errBadPicture, err)
		}
		return nil, nil, "", err
	}
	// the size the file claims, before any memory is set aside for it
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil {
		return nil, nil, "", fmt.Errorf("%w: %v", errBadPicture, err)
	} else if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxArtPixels/cfg.Height {
		return nil, nil, "", fmt.Errorf("%w: picture too large to open (%d x %d)", errBadPicture, cfg.Width, cfg.Height)
	}
	img, format, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, nil, "", fmt.Errorf("%w: %v", errBadPicture, err)
	}
	return img, b, format, nil
}

// rankedTo is closestTo's order for all the usable pictures, best first, at most n.
func rankedTo(pics []sgdbImage, ratio, min float64, n int) []sgdbImage {
	var out []sgdbImage
	for _, p := range pics {
		if p.URL == "" || p.Width <= 0 || p.Height <= 0 || p.Width*p.Height > maxArtPixels {
			continue
		}
		if r := float64(p.Width) / float64(p.Height); min > 0 && r < min {
			continue
		}
		out = append(out, p)
	}
	d := func(p sgdbImage) float64 { return math.Abs(float64(p.Width)/float64(p.Height) - ratio) }
	sort.SliceStable(out, func(i, j int) bool {
		if di, dj := d(out[i]), d(out[j]); di != dj {
			return di < dj
		}
		return out[i].Width*out[i].Height > out[j].Width*out[j].Height
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// marqueeOf makes the marquee for one of SteamGridDB's games, once a run: the hero whose
// shape is nearest the marquee's with the logo over it. A hero that comes down damaged
// or too big is passed over for the next nearest (three are tried); a hero or logo that
// could not be fetched at all is an error, and nothing is remembered, so it is asked
// again. nil with no error: SteamGridDB has neither.
func (c *sgdbClient) marqueeOf(id int) ([]byte, string, error) {
	art := c.artOf(id)
	if art.marqueeAsked {
		return art.marquee, art.marqueeNote, nil
	}
	var hero, logo image.Image
	heroes, err := c.pictures("heroes", id)
	if err != nil {
		return nil, "", err
	}
	for _, p := range rankedTo(heroes, float64(marqueeW)/marqueeH, 0, 3) {
		if hero, _, _, err = c.download(p.URL); err == nil {
			break
		}
		if !errors.Is(err, errBadPicture) { // not a logo-only marquee in its place: asked again next run
			return nil, "", fmt.Errorf("hero: %w", err)
		}
		logf("findart: a hero was passed over: %v", err)
	}
	logos, err := c.pictures("logos", id)
	if err != nil {
		return nil, "", err
	}
	var logoErr error
	tried := 0
	for _, p := range logos { // SteamGridDB lists the best first
		if p.URL == "" || p.Width*p.Height > maxArtPixels {
			continue
		}
		if tried++; tried > 3 {
			break
		}
		if logo, _, _, logoErr = c.download(p.URL); logoErr == nil {
			break
		}
		if !errors.Is(logoErr, errBadPicture) { // listed but could not be fetched: not a miss
			return nil, "", fmt.Errorf("logo: %w", logoErr)
		}
	}
	art.marqueeAsked = true
	if hero == nil && logo == nil {
		return nil, "", nil
	}
	m := buildMarquee(hero, logo)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, m, &jpeg.Options{Quality: 90}); err != nil {
		art.marqueeAsked = false
		return nil, "", err
	}
	art.marquee = buf.Bytes()
	art.marqueeNote = fmt.Sprintf("hero %v, logo %v, usable width %.0f%%", hero != nil, logo != nil, usableWidth(m)*100)
	return art.marquee, art.marqueeNote, nil
}

// imageOf fetches the tile picture for one of SteamGridDB's games, once a run: the wide
// shape Polycade's own tiles use, upright covers skipped. A picture that comes down
// damaged, or is not as wide as it was listed, is passed over for the next (three are
// tried). nil with no error: there is no wide picture.
func (c *sgdbClient) imageOf(id int) ([]byte, string, error) {
	art := c.artOf(id)
	if art.imageAsked {
		return art.image, art.imageExt, nil
	}
	grids, err := c.pictures("grids", id)
	if err != nil {
		return nil, "", err
	}
	for _, p := range rankedTo(grids, 460.0/215.0, 1.5, 3) {
		img, b, format, err := c.download(p.URL)
		if errors.Is(err, errBadPicture) {
			logf("findart: a tile picture was passed over: %v", err)
			continue
		}
		if err != nil {
			return nil, "", fmt.Errorf("grid: %w", err)
		}
		if bb := img.Bounds(); float64(bb.Dx())/float64(bb.Dy()) < 1.5 { // listed as wide, but is not
			continue
		}
		art.image, art.imageExt = b, ".png"
		if format == "jpeg" {
			art.imageExt = ".jpg"
		}
		break
	}
	art.imageAsked = true
	return art.image, art.imageExt, nil
}

// ---------- pictures ----------

// drawScaled draws src into r of dst, smoothly and over what is there. The resizing is
// shrink's, the one the tile pictures use: it reads the picture's bytes directly. Asking
// the picture for one pixel at a time, as this first did, set aside nine million small
// pieces of memory for every marquee and took ten times as long (BenchmarkBuildMarquee).
func drawScaled(dst *image.RGBA, r image.Rectangle, src image.Image) {
	if r.Empty() || src.Bounds().Empty() {
		return
	}
	draw.Draw(dst, r, shrink(src, r.Dx(), r.Dy()), image.Point{}, draw.Over)
}

// fitRect is the largest rectangle with src's shape that fits in box, centred.
func fitRect(src image.Rectangle, box image.Rectangle) image.Rectangle {
	s := math.Min(float64(box.Dx())/float64(src.Dx()), float64(box.Dy())/float64(src.Dy()))
	w, h := int(math.Round(float64(src.Dx())*s)), int(math.Round(float64(src.Dy())*s))
	x, y := box.Min.X+(box.Dx()-w)/2, box.Min.Y+(box.Dy()-h)/2
	return image.Rect(x, y, x+w, y+h)
}

// coverRect is the part of src, centred, with the shape of a w by h picture.
func coverRect(src image.Rectangle, w, h int) image.Rectangle {
	if float64(src.Dx())/float64(src.Dy()) > float64(w)/float64(h) {
		cw := int(math.Round(float64(src.Dy()) * float64(w) / float64(h)))
		x := src.Min.X + (src.Dx()-cw)/2
		return image.Rect(x, src.Min.Y, x+cw, src.Max.Y)
	}
	ch := int(math.Round(float64(src.Dx()) * float64(h) / float64(w)))
	y := src.Min.Y + (src.Dy()-ch)/2
	return image.Rect(src.Min.X, y, src.Max.X, y+ch)
}

type subImager interface {
	SubImage(r image.Rectangle) image.Image
}

// buildMarquee makes a 1920x360 marquee from a hero picture, a logo, or both.
func buildMarquee(hero, logo image.Image) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, marqueeW, marqueeH))
	draw.Draw(m, m.Bounds(), image.Black, image.Point{}, draw.Src)
	if hero != nil {
		hb := hero.Bounds()
		if float64(hb.Dx())/float64(hb.Dy()) >= 2.5 { // a wide banner: fill the marquee, trimming top and bottom
			if si, ok := hero.(subImager); ok {
				hero = si.SubImage(coverRect(hb, marqueeW, marqueeH))
			}
			drawScaled(m, m.Bounds(), hero)
		} else {
			drawScaled(m, fitRect(hb, m.Bounds()), hero)
		}
	}
	if logo != nil {
		box := image.Rect(40, 20, marqueeW-40, marqueeH-20) // the logo alone fills the marquee
		if hero != nil {
			box = image.Rect(marqueeW/2-560, 30, marqueeW/2+560, marqueeH-30) // over the hero: large, centred
		}
		drawScaled(m, fitRect(logo.Bounds(), box), logo)
	}
	return m
}

// usableWidth is the share of a picture's width that is not black, measured as the
// community art downloader does: on a 240x45 copy, the columns with at least two
// pixels brighter than near-black.
func usableWidth(img image.Image) float64 {
	s := image.NewRGBA(image.Rect(0, 0, 240, 45))
	drawScaled(s, s.Bounds(), img)
	left, right := 240, -1
	for x := 0; x < 240; x++ {
		lit := 0
		for y := 0; y < 45; y++ {
			c := s.RGBAAt(x, y)
			if c.A > 20 && max(c.R, c.G, c.B) > 32 {
				lit++
			}
		}
		if lit >= 2 {
			left, right = min(left, x), x
		}
	}
	if right < left {
		return 0
	}
	return float64(right-left+1) / 240
}

// ---------- the job ----------

func writeFileAtomic(p string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	// a temporary file of its own, flushed to the disk before it takes the name: two writers
	// of one file cannot write into each other, and a power cut leaves the old file or the new
	return writeFileSync(p, b, 0o644)
}

// missedWithin: the .none marker beside p was written less than d ago.
func missedWithin(p string, d time.Duration) bool {
	st, err := os.Stat(p + ".none")
	return err == nil && time.Since(st.ModTime()) < d
}

// missedRecently: SteamGridDB had nothing for this game and kind not long ago.
func missedRecently(p string) bool { return missedWithin(p, foundMissFor) }

// findArtFor looks up one game and saves what it can of what is missing.
// It reports which of the two it saved.
func (a *App) findArtFor(c *sgdbClient, g *Game, wantMarquee, wantImage bool) (gotMarquee, gotImage bool, err error) {
	sys, name := artPlace(g)
	if sys == "" {
		return
	}
	mq := filepath.Join(a.foundRoot(), sys, "marquees", name+".jpg")
	im := filepath.Join(a.foundRoot(), sys, "images", name)
	mqMiss, imMiss := a.missFile(sys, name, "marquee"), a.missFile(sys, name, "picture")
	wantMarquee = wantMarquee && !missedRecently(mqMiss) && artFile(a.foundRoot(), g, "marquees", stillExts...) == ""
	wantImage = wantImage && !missedRecently(imMiss) && artFile(a.foundRoot(), g, "images", stillExts...) == ""
	if !wantMarquee && !wantImage {
		return
	}
	miss := func(p string) { writeFileAtomic(p+".none", nil) }
	id, err := c.gameID(g.Title, g.Year)
	if err != nil || id == 0 {
		if err == nil {
			if wantMarquee {
				miss(mqMiss)
			}
			if wantImage {
				miss(imMiss)
			}
		}
		return
	}
	if wantMarquee {
		m, note, err := c.marqueeOf(id)
		if err != nil {
			return gotMarquee, gotImage, err
		}
		if m == nil {
			miss(mqMiss)
		} else {
			if err := writeFileAtomic(mq, m); err != nil {
				return gotMarquee, gotImage, err
			}
			gotMarquee = true
			logf("findart: %s: marquee (%s)", g.Title, note)
		}
	}
	if wantImage {
		b, ext, err := c.imageOf(id)
		if err != nil {
			return gotMarquee, gotImage, err
		}
		if b == nil { // no wide picture: the only true miss
			miss(imMiss)
			return gotMarquee, gotImage, nil
		}
		if err := writeFileAtomic(im+ext, b); err != nil {
			return gotMarquee, gotImage, err
		}
		gotImage = true
	}
	return gotMarquee, gotImage, nil
}

// findMissingArt is the job behind Find Missing Art. It reports progress as
// "findart" events and rescans when it found anything. With a big library it runs for
// hours, so it can be stopped (findStop): what it has found by then is kept.
func (a *App) findMissingArt() {
	// The page hears of progress a few times a second at most. A stream of events faster
	// than the page reads them gets its listener closed (see emit), and games that need
	// no request go by thousands to the second.
	var said time.Time
	say := func(m string) {
		a.setFindMsg(m)
		if time.Since(said) >= 200*time.Millisecond {
			said = time.Now()
			a.emit("findart", map[string]any{"msg": m})
		}
	}
	a.findStop.Store(false)
	a.setFindMsg("Looking for art…")
	defer a.setFindMsg("")
	// Noted on the disk before the first request: if Jollycade is closed, updated or loses
	// power part way, the next start sees the note and carries on (resumeFindArt). There is
	// no list of what is left to keep: what was found is on the disk, what was not there is
	// noted in the missed folders, and artWants leaves both out.
	a.setFindRun(true)
	key, artcade := a.sgdbKey(), a.artcadeOn()
	if key == "" && !artcade {
		a.setFindRun(false)
		a.emit("findart", map[string]any{"done": true, "error": "No SteamGridDB key yet."})
		return
	}
	_, _, _, games := a.artWants()
	boxArt := a.boxArtOn()
	c := &sgdbClient{key: key, cl: http.Client{Timeout: 20 * time.Second}}
	var ac *artcadeClient
	var ix artcadeIndex
	var marquees, images, bezels, failed, looked int
	var stop error
	stopped := false
	if artcade && len(games) > 0 {
		say("Reading the Artcade list…")
		ac = &artcadeClient{cl: http.Client{Timeout: 30 * time.Second}, stop: a.findStop.Load}
		var err error
		if ix, err = ac.load(games, map[string]bool{"marquees": true, "images": true, "bezels": true}); errors.Is(err, errArtcadeStopped) {
			games, stopped = nil, true // stopped while the list was being read: nothing was looked up
		} else if err != nil {
			logf("artcade: %v", err)
			if key == "" { // the note stays: with nothing else to ask, it is tried again at the next start
				a.emit("findart", map[string]any{"done": true, "error": "Artcade could not be reached."})
				return
			}
		}
	}
	for i, g := range games {
		if stopped = a.findStop.Load(); stopped {
			break
		}
		say(fmt.Sprintf("Looking up %d of %d: %s", i+1, len(games), g.Title))
		looked++
		wm, wi := needsMarquee(g), a.needsPicture(g, boxArt)
		if ix != nil {
			m, im, b := a.artcadeFor(ac, ix, g, wm, wi, a.needsBezel(g))
			if m {
				marquees++
				wm = false
			}
			if im {
				images++
				wi = false
			}
			if b {
				bezels++
			}
		}
		if key == "" || !wm && !wi {
			continue
		}
		m, im, err := a.findArtFor(c, g, wm, wi)
		if m {
			marquees++
		}
		if im {
			images++
		}
		if errors.Is(err, errSGDBKey) {
			stop = err
			break
		}
		if err != nil {
			failed++
			logf("findart: %s: %v", g.Title, err)
			if failed >= 5 && marquees+images == 0 { // offline, or SteamGridDB is down: stop rather than crawl through the list
				stop = err
				break
			}
		}
	}
	logf("findart: %d of %d games looked up, %d marquees, %d tile pictures and %d bezels found, %d errors, stopped by the owner: %v, stopped: %v", looked, len(games), marquees, images, bezels, failed, stopped, stop)
	// Finished, stopped by the owner, or the key was refused: the run is over. Stopped
	// because nothing could be reached (stop is set, and it is not the key): the note
	// stays, and the next start tries again.
	if stop == nil || errors.Is(stop, errSGDBKey) {
		a.setFindRun(false)
	}
	if marquees+images > 0 { // a bezel is looked for when the game starts: no scan needed
		a.rescan()
	}
	res := map[string]any{"done": true, "marquees": marquees, "images": images, "bezels": bezels, "looked": looked}
	switch {
	case stop != nil:
		res["error"] = stop.Error()
	case failed > 0: // the owner should know to try again, not read it as "nothing new"
		res["failed"] = failed
		res["error"] = fmt.Sprintf("Found %d marquees, %d pictures and %d bezels, but %d lookups failed. Try Find Missing Art again later.", marquees, images, bezels, failed)
	case stopped:
		res["stopped"] = true
	}
	a.emit("findart", res)
}

func (a *App) setFindRun(on bool) {
	a.stMu.Lock()
	if a.st.FindRun == on {
		a.stMu.Unlock()
		return
	}
	a.st.FindRun = on
	a.saveStateUnlock()
}

// resumeFindArt carries on a lookup that was under way when Jollycade last stopped.
func (a *App) resumeFindArt() {
	a.stMu.Lock()
	on := a.st.FindRun
	a.stMu.Unlock()
	if !on {
		return
	}
	if a.sgdbKey() == "" && !a.artcadeOn() { // the key was taken away since: nothing to carry on with
		a.setFindRun(false)
		return
	}
	if a.startExclusive("findart", a.findMissingArt) {
		logf("findart: carrying on with the lookup that was under way when Jollycade stopped")
		a.emit("findart", map[string]any{"resumed": true})
	}
}

func (a *App) getFindRunning() bool {
	a.jobsMu.Lock()
	defer a.jobsMu.Unlock()
	return a.jobs["findart"]
}

func (a *App) setFindMsg(m string) { a.setupMu.Lock(); a.findMsg = m; a.setupMu.Unlock() }
func (a *App) getFindMsg() string  { a.setupMu.Lock(); defer a.setupMu.Unlock(); return a.findMsg }

// hFindArt: GET tells what Find Missing Art would do; ?go=1 starts it and ?stop=1
// stops it after the game it is on; ?artcade=1 or 0 turns the Artcade collection on or off.
func (a *App) hFindArt(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("stop") == "1" {
		a.findStop.Store(true)
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	if v := r.URL.Query().Get("artcade"); v != "" {
		a.stMu.Lock()
		a.st.Artcade = v == "1"
		a.saveStateUnlock()
	}
	if r.URL.Query().Get("go") == "1" {
		if a.sgdbKey() == "" && !a.artcadeOn() {
			writeJSON(w, map[string]any{"ok": false, "error": "No SteamGridDB key yet."})
			return
		}
		if !a.startExclusive("findart", a.findMissingArt) {
			writeJSON(w, map[string]any{"ok": false, "error": "Already looking for art."})
			return
		}
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	if a.getFindRunning() { // working: what is left is not worth a walk through the library to count
		writeJSON(w, map[string]any{"key": true, "keyFile": a.p(sgdbKeyFile), "artcade": a.artcadeOn(), "marquees": 0, "images": 0, "bezels": 0, "busy": true, "msg": a.getFindMsg()})
		return
	}
	m, i, b, _ := a.artWants()
	writeJSON(w, map[string]any{"key": a.sgdbKey() != "", "keyFile": a.p(sgdbKeyFile), "artcade": a.artcadeOn(), "marquees": m, "images": i, "bezels": b, "busy": false, "msg": ""})
}
