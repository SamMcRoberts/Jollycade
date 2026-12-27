package main

import (
	"strings"
	"testing"
)

func TestYokeActions(t *testing.T) {
	for _, c := range []struct {
		x, y int
		b    uint32
		want string
	}{
		{0, 0, 0, ""},
		{-768, 1, 0, ""}, // the wobble it shows at rest
		{-24320, 0, 0, "left"},
		{22365, 0, 0, "right"},
		{0, -32000, 0, "down"},
		{0, 31987, 0, "up"},
		{-20000, 30000, 0, "up"},
		{0, 0, 1, "ok"},
		{0, 0, 2, "ok"},
		{0, 0, 4, "back"},
		{0, 0, 8, "back"},
	} {
		if got := strings.Join(yokeActions(c.x, c.y, c.b), ","); got != c.want {
			t.Errorf("%d,%d,%b: got %q, want %q", c.x, c.y, c.b, got, c.want)
		}
	}
}

func TestYokeScale(t *testing.T) {
	for _, c := range []struct {
		v, lo, hi int64
		want      int
	}{{0, 0, 255, -32768}, {255, 0, 255, 32767}, {-127, -127, 127, -32768}, {127, -127, 127, 32767}, {999, 0, 255, 32767}, {5, 0, 0, 0}} {
		if got := yokeScale(c.v, c.lo, c.hi); got != c.want {
			t.Errorf("%d in %d..%d: got %d, want %d", c.v, c.lo, c.hi, got, c.want)
		}
	}
	if m := yokeScale(128, 0, 255); m < -300 || m > 300 {
		t.Errorf("middle: %d", m)
	}
}
