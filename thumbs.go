package main

// Small copies of game pictures for the tiles. Artwork is often 2000 pixels wide and
// several megabytes; decoding a screenful of that for every few rows is what makes fast
// scrolling stutter. Copies are made once, kept in data\thumbs, and remade when the
// original changes. Pictures that are small already, or that cannot be read here, are
// served as they are.

import (
	"bufio"
	"fmt"
	"hash/fnv"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

var (
	thumbSlots = make(chan struct{}, 2) // pictures decoded at the same time: the menu needs the other cores
	thumbMu    sync.Mutex
	thumbBusy  = map[string]chan struct{}{}
	thumbNone  = map[string]bool{} // originals that are fine as they are, or unreadable
	thumbWarm  = map[int]bool{}
	thumbLive  atomic.Int32 // tiles on screen being served right now: warmThumbs stands back for them
)

// thumbKey names the copy of src at width w. It changes when the original does.
func thumbKey(src string, st os.FileInfo, w int, still bool) string {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s|%d|%d|%d", src, st.Size(), st.ModTime().UnixNano(), w)
	if still {
		h.Write([]byte("|still"))
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

// thumbWidth rounds a requested tile width up to one of a few sizes, 0 for none.
func thumbWidth(px int) int {
	if px <= 0 {
		return 0
	}
	for _, w := range []int{480, 720, 960} {
		if px <= w {
			return w
		}
	}
	return 1440
}

// thumb returns the path of a copy of src sized for a tile w pixels wide, or src itself. still:
// src is an animated picture, and the copy is its first frame, made however small src is.
func (a *App) thumb(src string, w int, still bool) string {
	st, err := os.Stat(src)
	if err != nil || w <= 0 {
		return src
	}
	key := thumbKey(src, st, w, still)
	base := a.p("data", "thumbs", key)
	for {
		for _, x := range []string{".jpg", ".png"} {
			if exists(base + x) {
				return base + x
			}
		}
		thumbMu.Lock()
		if thumbNone[key] {
			thumbMu.Unlock()
			return src
		}
		if c := thumbBusy[key]; c != nil { // being made for another request
			thumbMu.Unlock()
			<-c
			continue
		}
		c := make(chan struct{})
		thumbBusy[key] = c
		thumbMu.Unlock()

		// "<key>.orig" says the original is the one to serve. It is kept on disk so that a picture
		// that needs no copy is not opened and measured again after every restart.
		made := ""
		if !exists(base + ".orig") {
			thumbSlots <- struct{}{}
			var final bool
			made, final = makeThumb(src, base, w, still)
			<-thumbSlots
			if made == "" && final && os.MkdirAll(filepath.Dir(base), 0o755) == nil {
				os.WriteFile(base+".orig", nil, 0o644)
			}
		}

		thumbMu.Lock()
		if made == "" {
			thumbNone[key] = true
		}
		delete(thumbBusy, key)
		close(c)
		thumbMu.Unlock()
		if made == "" {
			return src
		}
		return made
	}
}

// makeThumb writes the copy and returns its path, "" when the original should be used. final
// says that answer will not change while the original stays as it is (it is small enough already,
// or cannot be read as a picture); a copy that could not be written is tried again another time.
func makeThumb(src, base string, w int, still bool) (path string, final bool) {
	defer func() {
		if e := recover(); e != nil { // a damaged picture must not take the menu down
			logf("thumb: %s: %v", src, e)
			path, final = "", true
		}
	}()
	f, err := os.Open(src)
	if err != nil {
		return "", false
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(bufio.NewReader(f))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > 60_000_000 {
		return "", true
	}
	// wide enough for the tile, and tall enough to cover it
	scale := max(float64(w)/float64(cfg.Width), 0.66*float64(w)/float64(cfg.Height))
	if scale > 0.75 && !still {
		return "", true
	}
	scale = min(scale, 1)
	if _, err := f.Seek(0, 0); err != nil {
		return "", false
	}
	img, _, err := image.Decode(bufio.NewReader(f))
	if err != nil {
		return "", true
	}
	small := shrink(img, max(1, int(float64(cfg.Width)*scale+0.5)), max(1, int(float64(cfg.Height)*scale+0.5)))
	if os.MkdirAll(filepath.Dir(base), 0o755) != nil {
		return "", false
	}
	tmp := base + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return "", false
	}
	path = base + ".jpg"
	if small.Opaque() {
		err = jpeg.Encode(out, small, &jpeg.Options{Quality: 88})
	} else {
		path = base + ".png"
		err = png.Encode(out, small)
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return "", false
	}
	return path, false
}

// shrink averages every source pixel that falls under each new one.
//
// It goes through the source one row at a time, the way the row lies in memory: each row is
// squeezed to the new width, then added to the one or two new rows it falls under. The first
// version went down every column of the whole picture instead, which for a 2000 pixel cover is
// sixteen megabytes read out of order; this one gives the same bytes in about a quarter of the
// time (TestShrinkMatchesReference, BenchmarkShrink).
func shrink(img image.Image, w, h int) *image.RGBA {
	b := img.Bounds()
	src, ok := img.(*image.RGBA)
	if !ok || b.Min != (image.Point{}) {
		src = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	}
	sw, sh := b.Dx(), b.Dy()
	type span struct {
		to, from int // offsets into a row of the result and a row of the source
		weight   float32
	}
	var xs []span
	across(sw, w, func(to, from int, weight float32) { xs = append(xs, span{to * 4, from * 4, weight}) })
	type part struct {
		to     int // row of the result
		weight float32
	}
	ys := make([][]part, sh)
	across(sh, h, func(to, from int, weight float32) { ys[from] = append(ys[from], part{to, weight}) })
	row := make([]float32, w*4)
	sum := make([]float32, w*h*4)
	for y := 0; y < sh; y++ {
		clear(row)
		s := src.Pix[y*src.Stride : y*src.Stride+sw*4]
		for _, x := range xs {
			p, d := s[x.from:x.from+4:x.from+4], row[x.to:x.to+4:x.to+4]
			d[0] += float32(p[0]) * x.weight
			d[1] += float32(p[1]) * x.weight
			d[2] += float32(p[2]) * x.weight
			d[3] += float32(p[3]) * x.weight
		}
		for _, p := range ys[y] {
			d := sum[p.to*w*4 : (p.to+1)*w*4]
			for i, v := range row {
				d[i] += v * p.weight
			}
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, v := range sum {
		out.Pix[i] = uint8(min(255, v+0.5))
	}
	return out
}

// across calls add for every old pixel (or row) that falls under each new one, with the share of
// the new one it covers.
func across(old, now int, add func(to, from int, weight float32)) {
	step := float64(old) / float64(now)
	for to := 0; to < now; to++ {
		lo, hi := float64(to)*step, float64(to+1)*step
		for from := int(lo); from < old && float64(from) < hi; from++ {
			part := min(hi, float64(from+1)) - max(lo, float64(from))
			if part > 0 {
				add(to, from, float32(part/step))
			}
		}
	}
}

// warmThumbs makes the copies for the whole library in the background, one at a time,
// the first time the menu asks for tiles of this size.
func (a *App) warmThumbs(w int) {
	thumbMu.Lock()
	started := thumbWarm[w]
	thumbWarm[w] = true
	thumbMu.Unlock()
	if started {
		return
	}
	go func() {
		t0 := time.Now()
		a.mu.RLock()
		games := a.games
		a.mu.RUnlock()
		// One listing of the folder says which copies exist. Asking about each file by name was
		// two or three disk lookups for every picture in the library, at every start.
		have := map[string]bool{}
		if es, err := os.ReadDir(a.p("data", "thumbs")); err == nil {
			for _, e := range es {
				have[e.Name()] = true
			}
		}
		n := 0
		for _, g := range games {
			if g.Image == "" {
				continue
			}
			st, err := os.Stat(g.Image)
			if err != nil {
				continue
			}
			still := g.Image == g.Motion
			key := thumbKey(g.Image, st, w, still)
			if have[key+".jpg"] || have[key+".png"] {
				n++
				continue
			}
			if have[key+".orig"] {
				continue
			}
			for thumbLive.Load() > 0 { // the tiles on screen come first
				time.Sleep(20 * time.Millisecond)
			}
			if a.thumb(g.Image, w, still) != g.Image {
				n++
			}
		}
		logf("thumbs: %d of %d pictures have a small copy, checked in %s", n, len(games), time.Since(t0).Round(time.Millisecond))
	}()
}
