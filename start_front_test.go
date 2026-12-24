package main

import (
	"testing"
	"time"
)

// A pretend screen: who is in front at each look, and what asking for the front does.
func TestStartWatch(t *testing.T) {
	const game, self, other = 10, 20, 30
	type screen struct {
		look   int
		front  int
		window bool
		menu   bool
		raised int
	}
	for _, c := range []struct {
		name    string
		each    func(s *screen) // before every look
		raise   func(s *screen) // what asking for the front changes
		raised  int
		settled bool
	}{
		{"comes forward by itself", func(s *screen) {
			s.window = true
			if s.look == 2 { // Jollycade is still in front for a moment after the window opens
				s.front = game
			}
		}, nil, 0, true},
		{"opens late and stays behind", func(s *screen) { s.window = s.look > 20 },
			func(s *screen) { s.front = game }, 1, true},
		{"nothing is in front", func(s *screen) {
			s.window = true
			if s.raised == 0 {
				s.front = 0
			}
		}, func(s *screen) { s.front = game }, 1, true},
		{"loses the front again when it changes to full screen", func(s *screen) {
			s.window = true
			if s.raised == 1 && s.look == 10 {
				s.front = self
			}
		}, func(s *screen) { s.front = game }, 2, true},
		{"never opens a window", func(s *screen) {}, func(s *screen) { t.Error("raised without a window") }, 0, false},
		{"another program is in front", func(s *screen) { s.window, s.front = true, other },
			func(s *screen) { t.Error("raised over another program") }, 0, false},
		{"the pause menu opens", func(s *screen) { s.window, s.menu = s.look > 3, s.look > 4 },
			func(s *screen) { t.Error("raised over the pause menu") }, 0, false},
		{"Windows refuses", func(s *screen) { s.window = true }, nil, 10, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &screen{front: self}
			w := startWatch{
				done:  make(chan struct{}),
				yield: func() bool { return s.menu },
				front: func() int {
					s.look++
					c.each(s)
					return s.front
				},
				opened: func() bool { return s.window },
				raise: func() bool {
					s.raised++
					if c.raise != nil {
						c.raise(s)
					}
					return true
				},
				game: game, self: self,
				tick: time.Millisecond, limit: 300 * time.Millisecond,
			}
			if raised, ok := w.run(); raised != c.raised || ok != c.settled {
				t.Fatalf("raised %d times, settled %v; want %d, %v", raised, ok, c.raised, c.settled)
			}
		})
	}

	done := make(chan struct{})
	close(done)
	if raised, ok := (startWatch{done: done, tick: time.Hour, limit: time.Hour}).run(); raised != 0 || ok {
		t.Fatal("the watch must stop when the game ends")
	}
}
