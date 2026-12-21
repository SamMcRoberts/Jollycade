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
	"time"
)

var (
	thumbSlots = make(chan struct{}, 2) // pictures decoded at the same time: the menu needs the other cores
	thumbMu    sync.Mutex
	thumbBusy  = map[string]chan struct{}{}
	thumbNone  = map[string]bool{} // originals that are fine as they are, or unreadable
	thumbWarm  = map[int]bool{}
)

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

// thumb returns the path of a copy of src sized for a tile w pixels wide, or src itself.
func (a *App) thumb(src string, w int) string {
	st, err := os.Stat(src)
	if err != nil || w <= 0 {
		return src
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%s|%d|%d|%d", src, st.Size(), st.ModTime().UnixNano(), w)
	key := fmt.Sprintf("%016x", h.Sum64())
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

		thumbSlots <- struct{}{}
		made := makeThumb(src, base, w)
		<-thumbSlots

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

// makeThumb writes the copy and returns its path, "" when the original should be used.
func makeThumb(src, base string, w int) (path string) {
	defer func() {
		if e := recover(); e != nil { // a damaged picture must not take the menu down
			logf("thumb: %s: %v", src, e)
			path = ""
		}
	}()
	f, err := os.Open(src)
	if err != nil {
		return ""
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(bufio.NewReader(f))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > 60_000_000 {
		return ""
	}
	// wide enough for the tile, and tall enough to cover it
	scale := max(float64(w)/float64(cfg.Width), 0.66*float64(w)/float64(cfg.Height))
	if scale > 0.75 {
		return ""
	}
	if _, err := f.Seek(0, 0); err != nil {
		return ""
	}
	img, _, err := image.Decode(bufio.NewReader(f))
	if err != nil {
		return ""
	}
	small := shrink(img, max(1, int(float64(cfg.Width)*scale+0.5)), max(1, int(float64(cfg.Height)*scale+0.5)))
	if os.MkdirAll(filepath.Dir(base), 0o755) != nil {
		return ""
	}
	tmp := base + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return ""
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
		return ""
	}
	return path
}

// shrink averages every source pixel that falls under each new one.
func shrink(img image.Image, w, h int) *image.RGBA {
	b := img.Bounds()
	src, ok := img.(*image.RGBA)
	if !ok || b.Min != (image.Point{}) {
		src = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	}
	sw, sh := b.Dx(), b.Dy()
	mid := make([]float32, w*sh*4) // columns first, then rows
	across(sw, w, func(x, from int, weight float32) {
		for y := 0; y < sh; y++ {
			s, d := src.Pix[y*src.Stride+from*4:], mid[(y*w+x)*4:]
			for c := 0; c < 4; c++ {
				d[c] += float32(s[c]) * weight
			}
		}
	})
	sum := make([]float32, w*h*4)
	across(sh, h, func(y, from int, weight float32) {
		s, d := mid[from*w*4:(from+1)*w*4], sum[y*w*4:(y+1)*w*4]
		for i, v := range s {
			d[i] += v * weight
		}
	})
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, v := range sum {
		out.Pix[i] = uint8(min(255, v+0.5))
	}
	return out
}

// across calls add for each old position under each new one, with its share of it.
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
		n := 0
		for _, g := range games {
			if g.Image != "" && a.thumb(g.Image, w) != g.Image {
				n++
			}
		}
		logf("thumbs: %d of %d pictures have a small copy, checked in %s", n, len(games), time.Since(t0).Round(time.Millisecond))
	}()
}
