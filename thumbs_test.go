package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func writePNG(t *testing.T, path string, w, h int, at func(x, y int) color.NRGBA) {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m.SetNRGBA(x, y, at(x, y))
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, m); err != nil {
		t.Fatal(err)
	}
}

func readImage(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestThumbs(t *testing.T) {
	a := &App{dir: t.TempDir()}
	in := t.TempDir()
	halves := func(alpha uint8) func(x, y int) color.NRGBA {
		return func(x, y int) color.NRGBA {
			if x < 1000 {
				return color.NRGBA{200, 0, 0, 255}
			}
			return color.NRGBA{0, 0, 200, alpha}
		}
	}

	wide := filepath.Join(in, "wide.png")
	writePNG(t, wide, 2000, 1000, halves(255))
	var wg sync.WaitGroup
	got := make([]string, 6)
	for i := range got { // several tiles asking at once share one copy
		wg.Add(1)
		go func() { defer wg.Done(); got[i] = a.thumb(wide, 480, false) }()
	}
	wg.Wait()
	for _, p := range got {
		if p != got[0] || filepath.Ext(p) != ".jpg" {
			t.Fatalf("copies: %v", got)
		}
	}
	m := readImage(t, got[0])
	if w, h := m.Bounds().Dx(), m.Bounds().Dy(); w < 480 || w > 700 || w != h*2 && w != h*2-1 && w != h*2+1 {
		t.Fatalf("size %dx%d", w, h)
	}
	r, _, b, _ := m.At(20, 20).RGBA()
	r2, _, b2, _ := m.At(m.Bounds().Dx()-20, 20).RGBA()
	if r>>8 < 180 || b>>8 > 20 || r2>>8 > 20 || b2>>8 < 180 {
		t.Fatal("colours moved")
	}

	clear := filepath.Join(in, "clear.png")
	writePNG(t, clear, 2000, 1000, halves(0))
	p := a.thumb(clear, 480, false)
	if filepath.Ext(p) != ".png" {
		t.Fatalf("a see-through picture stays a png: %s", p)
	}
	if _, _, _, al := readImage(t, p).At(500, 20).RGBA(); al != 0 {
		t.Fatal("see-through part was filled in")
	}

	small := filepath.Join(in, "small.png")
	writePNG(t, small, 460, 215, halves(255))
	bad := filepath.Join(in, "bad.png")
	os.WriteFile(bad, []byte("not a picture"), 0o644)
	for _, p := range []string{small, bad, filepath.Join(in, "missing.png")} {
		if a.thumb(p, 480, false) != p {
			t.Fatalf("%s should be served as it is", p)
		}
	}

	writePNG(t, wide, 1800, 900, halves(255))
	os.Chtimes(wide, time.Now(), time.Now().Add(time.Hour))
	if a.thumb(wide, 480, false) == got[0] {
		t.Fatal("new artwork gets a new copy")
	}
}
