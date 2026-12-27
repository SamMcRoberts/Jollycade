package main

// Game Detail: how hard a standalone emulator is asked to work, chosen from the PC's
// hardware and adjustable by the owner. Jollycade runs on any PC cabinet, from a mini PC
// with graphics built into its processor to one with a real graphics card, and an
// emulator's own defaults suit neither end.
//
// There are four levels. Auto picks one from the processor and the graphics adapter; the
// owner can pick another in Settings > Emulators. The settings a level stands for are
// written into the emulator's settings before each start, so they are Jollycade's:
// changing them inside the emulator lasts until the next game.
//
// So far only Eden (Switch) is wired to it. PCSX2 and RPCS3 run on their own defaults.

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
)

var detailNames = []string{"auto", "fastest", "fast", "balanced", "sharp"}

// detailPref is the owner's choice: 0 for auto, else a level 1 to 4. It lives in the saved
// state and is mirrored here for the code that prepares an emulator.
var detailPref atomic.Int32

type hardware struct {
	CPU     string `json:"cpu"`
	Threads int    `json:"threads"`
	GPU     string `json:"gpu"`
	VRAM    uint64 `json:"vram"` // the adapter's own memory in bytes: small or zero for graphics built into the processor
}

var (
	hwOnce sync.Once
	hwNow  hardware
)

func hardwareNow() hardware {
	hwOnce.Do(func() {
		hwNow = readHardware()
		logf("hardware: %s, %d threads, %s, %d MB of its own: game detail on auto is %q", hwNow.CPU, hwNow.Threads, hwNow.GPU, hwNow.VRAM>>20, detailNames[autoDetail(hwNow)])
	})
	return hwNow
}

// Graphics built into a processor, by the names Windows gives them. "Radeon Graphics"
// with nothing after it is AMD's name for those; its cards carry a model (RX 6600).
var reIntegrated = regexp.MustCompile(`(?i)intel.*(u?hd|iris|arc\(tm\) graphics$)|radeon(\(tm\))? (graphics$|vega|r[357] graphics)|microsoft basic`)

func integratedGPU(h hardware) bool {
	return reIntegrated.MatchString(strings.TrimSpace(h.GPU)) || h.VRAM < 3<<30
}

// autoDetail is the level for a PC. With nothing known about the graphics it is "fast",
// the level a weak machine can still run.
func autoDetail(h hardware) int {
	switch {
	case h.GPU == "" && h.VRAM == 0:
		return 2
	case integratedGPU(h):
		if h.Threads < 8 {
			return 1
		}
		return 2
	case h.VRAM < 6<<30 || h.Threads < 8:
		return 3
	}
	return 4
}

func detailLevel() int {
	if n := int(detailPref.Load()); n >= 1 && n <= 4 {
		return n
	}
	return autoDetail(hardwareNow())
}

// detailLabel is what Settings shows: the choice, and what auto came to.
func detailLabel() string {
	if n := int(detailPref.Load()); n >= 1 && n <= 4 {
		return detailNames[n]
	}
	return fmt.Sprintf("auto (%s)", detailNames[autoDetail(hardwareNow())])
}

func setDetail(name string) bool {
	for i, n := range detailNames {
		if n == name {
			detailPref.Store(int32(i))
			return true
		}
	}
	return false
}
