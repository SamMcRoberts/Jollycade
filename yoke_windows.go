package main

import (
	"encoding/binary"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pHidPGetSpecificValueCaps = modHID.NewProc("HidP_GetSpecificValueCaps")
	pHidPGetUsageValue        = modHID.NewProc("HidP_GetUsageValue")
	pHidPGetUsages            = modHID.NewProc("HidP_GetUsages")

	yokeMu   sync.Mutex
	yokeHeld []string // the menu actions the yoke is holding down now
)

func setYoke(a []string) { yokeMu.Lock(); yokeHeld = a; yokeMu.Unlock() }
func yokeNow() []string  { yokeMu.Lock(); defer yokeMu.Unlock(); return yokeHeld }

// yokeWatcher keeps yokeHeld up to date, and finds the yoke again after it is unplugged.
func yokeWatcher() {
	for {
		readYoke()
		time.Sleep(2 * time.Second)
	}
}

type yokeAxis struct {
	lo, hi int64
	bits   uint
}

func readYoke() {
	h, err := hidOpen(yokeHID, windows.GENERIC_READ, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	var pp uintptr
	if r, _, _ := pHidDGetPreparsedData.Call(uintptr(h), uintptr(unsafe.Pointer(&pp))); byte(r) == 0 || pp == 0 {
		return
	}
	defer pHidDFreePreparsedData.Call(pp)
	var caps [32]uint16 // HIDP_CAPS, as in hidDevices
	if r, _, _ := pHidPGetCaps.Call(pp, uintptr(unsafe.Pointer(&caps[0]))); uint32(r) != hidpStatusSuccess || caps[2] == 0 {
		return
	}
	x, ok1 := yokeAxisCaps(pp, 0x30)
	y, ok2 := yokeAxisCaps(pp, 0x31)
	if !ok1 || !ok2 {
		logf("yoke: no stick found on it")
		return
	}
	logf("yoke: connected")
	atomic.AddInt32(&padCount, 1)
	defer func() {
		setYoke(nil)
		atomic.AddInt32(&padCount, -1)
		logf("yoke: disconnected")
	}()
	buf := make([]byte, caps[2])
	seen := map[string]bool{}
	for {
		var n uint32
		if err := windows.ReadFile(h, buf, &n, nil); err != nil || n == 0 {
			return
		}
		vx, ok1 := yokeValue(pp, 0x30, buf[:n], x)
		vy, ok2 := yokeValue(pp, 0x31, buf[:n], y)
		if !ok1 || !ok2 { // some other kind of report
			continue
		}
		acts := yokeActions(vx, vy, yokeButtons(pp, buf[:n]))
		for _, a := range acts {
			if !seen[a] {
				seen[a] = true
				logf("yoke: first %s", strings.ToUpper(a))
			}
		}
		setYoke(acts)
	}
}

func yokeAxisCaps(pp uintptr, usage uint16) (yokeAxis, bool) {
	var vc [72]byte // HIDP_VALUE_CAPS
	n := uint16(1)
	r, _, _ := pHidPGetSpecificValueCaps.Call(0, 1, 0, uintptr(usage), uintptr(unsafe.Pointer(&vc[0])), uintptr(unsafe.Pointer(&n)), pp)
	if uint32(r) != hidpStatusSuccess || n == 0 {
		return yokeAxis{}, false
	}
	a := yokeAxis{
		bits: uint(binary.LittleEndian.Uint16(vc[18:])),
		lo:   int64(int32(binary.LittleEndian.Uint32(vc[40:]))),
		hi:   int64(int32(binary.LittleEndian.Uint32(vc[44:]))),
	}
	if a.hi < a.lo && a.bits < 64 { // 0..65535 written as 0..-1
		a.hi += 1 << a.bits
	}
	return a, a.hi > a.lo
}

func yokeValue(pp uintptr, usage uint16, rep []byte, a yokeAxis) (int, bool) {
	var v uint32
	r, _, _ := pHidPGetUsageValue.Call(0, 1, 0, uintptr(usage), uintptr(unsafe.Pointer(&v)), pp, uintptr(unsafe.Pointer(&rep[0])), uintptr(len(rep)))
	if uint32(r) != hidpStatusSuccess {
		return 0, false
	}
	n := int64(v)
	if a.lo < 0 && a.bits > 0 && a.bits < 64 && n >= 1<<(a.bits-1) { // a signed value comes back unsigned
		n -= 1 << a.bits
	}
	return yokeScale(n, a.lo, a.hi), true
}

func yokeButtons(pp uintptr, rep []byte) (b uint32) {
	var us [32]uint16
	n := uint32(len(us))
	r, _, _ := pHidPGetUsages.Call(0, 9, 0, uintptr(unsafe.Pointer(&us[0])), uintptr(unsafe.Pointer(&n)), pp, uintptr(unsafe.Pointer(&rep[0])), uintptr(len(rep)))
	if uint32(r) != hidpStatusSuccess {
		return 0
	}
	for _, u := range us[:min(int(n), len(us))] {
		if u >= 1 && u <= 32 {
			b |= 1 << (u - 1)
		}
	}
	return b
}
