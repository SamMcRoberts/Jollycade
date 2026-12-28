package main

// Artcade: a shared collection of arcade marquees, bezels and tile pictures that Polycade
// owners put together for the community art downloader. It is run by other Polycade
// owners, not by Jollycade or Polycade, so it is off until the owner turns it on in
// Settings > Games > Artcade Art. When it is on, Find Missing Art looks there first and
// SteamGridDB fills what is still missing.
//
// The collection is a public bucket listing, laid out as
//	Marquees/Static/<folder>/marquee-<name>.jpg     Community-Marquees/Static/<folder>/...
//	Headers/Static/<folder>/header-<name>.png       Community-Headers/Static/<folder>/...
//	Bezels/<folder>/<name>.zip                      Community-Bezels/<folder>/...
// where <folder> is a Polycade system folder (arcade, arcade1 to arcade5, nes, snes...)
// and <name> is the MAME set name for arcade games, the title for the rest. Only exact
// names are taken, official art before community art, and only the folders the games
// being looked up need are listed, once per run.

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	artcadeBase = "https://a7h0.c1.e2-10.dev/artcade"
	artcadeGap  = 200 * time.Millisecond // between requests
)

// arcadeFolders are where Artcade keeps arcade art, split by set name.
var arcadeFolders = []string{"arcade", "arcade1", "arcade2", "arcade3", "arcade4", "arcade5"}

// artcadeKinds: for each kind of found art, Artcade's official and community prefixes
// and the word its file names start with.
var artcadeKinds = map[string]struct{ official, community, word string }{
	"marquees": {"Marquees/Static/", "Community-Marquees/Static/", "marquee"},
	"images":   {"Headers/Static/", "Community-Headers/Static/", "header"},
	"bezels":   {"Bezels/", "Community-Bezels/", "bezel"},
}

func (a *App) artcadeOn() bool {
	a.stMu.Lock()
	defer a.stMu.Unlock()
	return a.st.Artcade
}

// isArcadeGame: art for it goes by the MAME set name.
func isArcadeGame(g *Game) bool {
	s := systemByID[g.Sys]
	return s != nil && (s.Arcade || s.romSet())
}

// needsBezel: a game MAME runs that has no artwork file anywhere Jollycade looks.
func (a *App) needsBezel(g *Game) bool {
	s := systemByID[g.Sys]
	return s.romSet() && a.mameBezelDir(g) == ""
}

// bezelFinder answers needsBezel for a whole library, for artWants: it looks in the same
// folders as mameBezelDir, but lists each once instead of asking the disk game by game.
func (a *App) bezelFinder() func(*Game) bool {
	a.cfgMu.RLock()
	art, imp := a.cfg.ArtFolder, a.cfg.ImportFrom
	a.cfgMu.RUnlock()
	if imp != "" {
		imp = filepath.Dir(filepath.Clean(imp))
	}
	found := a.foundRoot()
	seen := map[string]map[string]bool{} // folder -> lower-case file names
	has := func(dir, file string) bool {
		names, ok := seen[dir]
		if !ok {
			names = map[string]bool{}
			ents, _ := os.ReadDir(dir)
			for _, e := range ents {
				if !e.IsDir() {
					names[strings.ToLower(e.Name())] = true
				}
			}
			seen[dir] = names
		}
		return names[file]
	}
	return func(g *Game) bool {
		if s := systemByID[g.Sys]; !s.romSet() {
			return false
		}
		sys, _ := artPlace(g)
		file := strings.ToLower(stem(g.Path) + ".zip") // MAME only opens artwork named after the set
		dirs := append(artDirs(art, sys, "bezels"), artDirs(found, sys, "bezels")...)
		if pm := polycadeMetaFor(g.Path); pm != nil && pm.Bezel != "" {
			dirs = append(dirs, filepath.Dir(pm.Bezel))
		}
		if imp != "" {
			dirs = append(dirs, imp)
		}
		for _, d := range dirs {
			if has(d, file) {
				return false
			}
		}
		return true
	}
}

// artcadeFolders are the Artcade folders that may hold the game's art.
func artcadeFolders(g *Game) []string {
	if isArcadeGame(g) {
		return arcadeFolders
	}
	if sys, _ := artPlace(g); sys != "" {
		return []string{strings.ToLower(sys)}
	}
	return nil
}

// artcadeNames are the names the game's art may go by, normalized: for arcade games the
// MAME set name first, then the title (some tile pictures go by title).
func artcadeNames(g *Game) []string {
	first, second := g.Title, stem(g.Path)
	if isArcadeGame(g) {
		first, second = second, first
	}
	var out []string
	for _, n := range []string{first, second} {
		if n = sgdbNorm(n); n != "" && (len(out) == 0 || out[0] != n) {
			out = append(out, n)
		}
	}
	return out
}

// artcadeIndex is one run's listing: kind, then folder, then name, then keys, official first.
type artcadeIndex map[string]map[string]map[string][]string

func (ix artcadeIndex) find(kind string, g *Game) []string {
	var keys []string
	for _, f := range artcadeFolders(g) {
		for _, n := range artcadeNames(g) {
			keys = append(keys, ix[kind][f][n]...)
		}
	}
	return keys
}

type artcadeClient struct {
	cl   http.Client
	last time.Time
	stop func() bool // the owner chose Stop: asked between requests while the list is read
}

var errArtcadeStopped = errors.New("stopped")

func (c *artcadeClient) wait() {
	if d := artcadeGap - time.Since(c.last); d > 0 {
		time.Sleep(d)
	}
	c.last = time.Now()
}

// get fetches one address, at most max bytes.
func (c *artcadeClient) get(u string, max int64) ([]byte, error) {
	c.wait()
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Jollycade/"+version)
	resp, err := c.cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Artcade answered HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("Artcade sent a file that is too big")
	}
	return b, nil
}

// list reads every key under a prefix, a page at a time.
func (c *artcadeClient) list(prefix string) ([]string, error) {
	var keys []string
	marker := ""
	for page := 0; page < 100; page++ {
		if c.stop != nil && c.stop() { // a big library needs a few hundred of these requests
			return nil, errArtcadeStopped
		}
		q := url.Values{"prefix": {prefix}}
		if marker != "" {
			q.Set("marker", marker)
		}
		b, err := c.get(artcadeBase+"?"+q.Encode(), 8<<20)
		if err != nil {
			return nil, err
		}
		var res struct {
			IsTruncated bool
			NextMarker  string
			Contents    []struct{ Key string }
		}
		if err := xml.Unmarshal(b, &res); err != nil {
			return nil, fmt.Errorf("Artcade's list could not be read: %v", err)
		}
		for _, o := range res.Contents {
			keys = append(keys, o.Key)
		}
		if !res.IsTruncated || len(res.Contents) == 0 {
			return keys, nil
		}
		marker = res.NextMarker
		if marker == "" {
			marker = res.Contents[len(res.Contents)-1].Key
		}
	}
	return keys, nil
}

// loadArtcade lists the folders the games need, for the kinds wanted.
func (c *artcadeClient) load(games []*Game, kinds map[string]bool) (artcadeIndex, error) {
	folders := map[string]bool{}
	for _, g := range games {
		for _, f := range artcadeFolders(g) {
			folders[f] = true
		}
	}
	ix := artcadeIndex{}
	for kind := range kinds {
		k := artcadeKinds[kind]
		ix[kind] = map[string]map[string][]string{}
		for _, top := range []string{k.official, k.community} {
			for f := range folders {
				if kind == "bezels" && !strings.HasPrefix(f, "arcade") {
					continue // bezels are for MAME only
				}
				keys, err := c.list(top + f + "/")
				if err != nil {
					return nil, err
				}
				for _, key := range keys {
					file := key[strings.LastIndex(key, "/")+1:]
					name := strings.TrimSuffix(file, filepath.Ext(file))
					if name == "" {
						continue // the folder itself
					}
					if n := strings.ToLower(name); strings.HasPrefix(n, k.word) {
						name = name[len(k.word):]
					}
					n := sgdbNorm(name)
					if ix[kind][f] == nil {
						ix[kind][f] = map[string][]string{}
					}
					ix[kind][f][n] = append(ix[kind][f][n], key)
				}
			}
		}
	}
	return ix, nil
}

func artcadeURL(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return artcadeBase + "/" + strings.Join(parts, "/")
}

// picture downloads and decodes one picture.
func (c *artcadeClient) picture(key string) (image.Image, []byte, string, error) {
	b, err := c.get(artcadeURL(key), 16<<20)
	if err != nil {
		return nil, nil, "", err
	}
	// the size the file claims, before any memory is set aside for it (as sgdbClient.download)
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil {
		return nil, nil, "", fmt.Errorf("%w: %v", errArtcadeFile, err)
	} else if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxArtPixels/cfg.Height {
		return nil, nil, "", fmt.Errorf("%w: picture too large to open (%d x %d)", errArtcadeFile, cfg.Width, cfg.Height)
	}
	img, format, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, nil, "", fmt.Errorf("%w: %v", errArtcadeFile, err)
	}
	return img, b, format, nil
}

// fitMarquee puts a marquee picture on a black 1920x360 canvas, whole and unstretched.
func fitMarquee(src image.Image) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, marqueeW, marqueeH))
	draw.Draw(m, m.Bounds(), image.Black, image.Point{}, draw.Src)
	drawScaled(m, fitRect(src.Bounds(), m.Bounds()), src)
	return m
}

// checkBezelZip looks over a bezel before it is kept. The file is handed to MAME as it
// is, from a collection nobody checks, so only a plain one is taken: a zip of modest size
// with a layout in it, and no script in the layout. MAME runs a layout's script when the
// game starts, and a bezel has no need of one.
func checkBezelZip(b []byte) error {
	bad := func(why string) error { return fmt.Errorf("%w: %s", errArtcadeFile, why) }
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return bad("not a MAME artwork file")
	}
	if len(zr.File) > 200 {
		return bad("too many files for a bezel")
	}
	var total uint64
	layouts := 0
	for _, f := range zr.File {
		if total += f.UncompressedSize64; total > 256<<20 {
			return bad("too big once unpacked")
		}
		if !strings.EqualFold(filepath.Ext(f.Name), ".lay") {
			continue
		}
		layouts++
		if f.UncompressedSize64 > 2<<20 {
			return bad("its layout is too big")
		}
		r, err := f.Open()
		if err != nil {
			return bad("its layout could not be read")
		}
		lay, err := io.ReadAll(io.LimitReader(r, 2<<20+1))
		r.Close()
		if err != nil || len(lay) > 2<<20 {
			return bad("its layout could not be read")
		}
		if why := layoutTrouble(lay); why != "" {
			return bad(why)
		}
	}
	if layouts == 0 {
		return bad("no layout in it")
	}
	return nil
}

// layoutTrouble reads a MAME layout the way MAME will, as XML, and says what is wrong with
// it: "" when it is plain UTF-8 XML with no script element. Looking for the bytes "<script"
// missed a layout saved in another encoding (UTF-16 has a zero between every letter), which
// MAME reads and runs all the same.
func layoutTrouble(lay []byte) string {
	if !utf8.Valid(lay) || bytes.IndexByte(lay, 0) >= 0 {
		return "its layout is not plain UTF-8 text"
	}
	d := xml.NewDecoder(bytes.NewReader(lay))
	d.CharsetReader = func(label string, r io.Reader) (io.Reader, error) { // an encoding="…" other than UTF-8
		return nil, fmt.Errorf("encoding %q", label)
	}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return ""
		}
		if err != nil {
			return "its layout is not well-formed XML"
		}
		if el, ok := tok.(xml.StartElement); ok && strings.EqualFold(el.Name.Local, "script") {
			return "its layout has a script in it"
		}
	}
}

// errArtcadeFile: Artcade handed over a file that is not usable art. Asking again would
// get the same file, so unlike a failed fetch it does not keep the game from being noted.
var errArtcadeFile = errors.New("not usable art")

// artcadeFor saves what Artcade has of what the game is missing, and reports which it saved.
// Once Artcade has given what it has, a marker notes it for foundMissFor; a fetch or save
// that failed leaves none, so the next run asks again.
func (a *App) artcadeFor(c *artcadeClient, ix artcadeIndex, g *Game, wantMarquee, wantImage, wantBezel bool) (gotMarquee, gotImage, gotBezel bool) {
	sys, name := artPlace(g)
	if sys == "" {
		return
	}
	asked := a.missFile(sys, name, "artcade")
	if missedRecently(asked) {
		return
	}
	retry := false
	failed := func(key string, err error) {
		logf("artcade: %s: %s: %v", g.Title, key, err)
		retry = retry || !errors.Is(err, errArtcadeFile)
	}
	root := a.foundRoot()
	if wantMarquee && artFile(root, g, "marquees", stillExts...) == "" {
		// the community downloader's rule: of the exact matches, the one that fills the most width
		var best *image.RGBA
		bestW := -1.0
		for i, key := range ix.find("marquees", g) {
			if i == 4 {
				break
			}
			img, _, _, err := c.picture(key)
			if err != nil {
				failed(key, err)
				continue
			}
			m := fitMarquee(img)
			if w := usableWidth(m); w > bestW {
				best, bestW = m, w
			}
		}
		if best != nil {
			var buf bytes.Buffer
			err := jpeg.Encode(&buf, best, &jpeg.Options{Quality: 90})
			if err == nil {
				err = writeFileAtomic(filepath.Join(root, sys, "marquees", name+".jpg"), buf.Bytes())
			}
			if err != nil {
				failed("marquee", err)
			} else {
				gotMarquee = true
				logf("artcade: %s: marquee (usable width %.0f%%)", g.Title, bestW*100)
			}
		}
	}
	if wantImage && artFile(root, g, "images", stillExts...) == "" {
		for _, key := range ix.find("images", g) {
			img, b, format, err := c.picture(key)
			if err != nil {
				failed(key, err)
				continue
			}
			if bb := img.Bounds(); float64(bb.Dx())/float64(bb.Dy()) < 1.5 { // not the wide tile shape
				continue
			}
			ext := ".png"
			if format == "jpeg" {
				ext = ".jpg"
			}
			if err := writeFileAtomic(filepath.Join(root, sys, "images", name+ext), b); err != nil {
				failed(key, err)
				continue
			}
			gotImage = true
			break
		}
	}
	if wantBezel {
		for _, key := range ix.find("bezels", g) {
			b, err := c.get(artcadeURL(key), 64<<20)
			if err == nil {
				err = checkBezelZip(b)
			}
			if err == nil {
				err = writeFileAtomic(filepath.Join(root, sys, "bezels", name+".zip"), b)
			}
			if err != nil {
				failed(key, err)
				continue
			}
			gotBezel = true
			break
		}
	}
	if !retry {
		writeFileAtomic(asked+".none", nil)
	}
	return
}
