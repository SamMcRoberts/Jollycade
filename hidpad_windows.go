package main

// Controllers Windows does not offer through XInput: finding them, what XInput itself
// says about its own, and the reader for a Switch Pro Controller (switchpad.go).

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// padMax is how many pads padWatcher follows: XInput's four, then pads read here.
const padMax = 8

var pHidDGetAttributes = modHID.NewProc("HidD_GetAttributes")

// hidPads lists the connected game controllers Jollycade knows how to name for an
// emulator and that are not XInput pads. So far: the Switch Pro Controller.
func hidPads() (out []hidPad) {
	defer func() {
		if r := recover(); r != nil {
			logf("hid pads: %v", r)
		}
	}()
	paths, err := windows.CM_Get_Device_Interface_List("", &hidInterfaceGUID, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
	if err != nil {
		return nil
	}
	for _, path := range paths {
		low := strings.ToLower(path)
		if !strings.Contains(low, "057e") || !strings.Contains(low, "2009") { // a cheap look before opening anything
			continue
		}
		p16, err := windows.UTF16PtrFromString(path)
		if err != nil {
			continue
		}
		h, err := windows.CreateFile(p16, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			continue
		}
		var at struct {
			Size                     uint32
			Vendor, Product, Version uint16
		}
		at.Size = uint32(unsafe.Sizeof(at))
		r, _, _ := pHidDGetAttributes.Call(uintptr(h), uintptr(unsafe.Pointer(&at)))
		windows.CloseHandle(h)
		if r == 0 || at.Vendor != nintendoVendor || at.Product != switchProProduct {
			continue
		}
		// Bluetooth HID devices sit under the Bluetooth HID service's class GUID.
		out = append(out, hidPad{Path: path, Vendor: at.Vendor, Product: at.Product, Version: at.Version, Bluetooth: strings.Contains(low, "00001124-0000-1000-8000-00805f9b34fb")})
	}
	return out
}

var (
	xinputOnce   sync.Once
	xinputCapsEx uintptr // XInputGetCapabilitiesEx, ordinal 108: the call SDL makes for the same numbers
	xinputCaps   uintptr
)

// xinputInfo is what XInput says the pad in a slot is. ok is false for an empty slot.
func xinputInfo(slot int) (p xinputPad, ok bool) {
	xinputOnce.Do(func() {
		h, err := windows.LoadLibrary("xinput1_4.dll")
		if err != nil {
			return
		}
		xinputCapsEx, _ = windows.GetProcAddressByOrdinal(h, 108)
		xinputCaps, _ = windows.GetProcAddress(h, "XInputGetCapabilities")
	})
	type caps struct {
		Type, SubType byte
		Flags         uint16
		Gamepad       [12]byte
		Vibration     [4]byte
	}
	var ex struct {
		caps
		Vendor, Product, Version uint16
		_                        uint16
		_                        uint32
	}
	if xinputCapsEx != 0 {
		if r, _, _ := syscall.SyscallN(xinputCapsEx, 1, uintptr(slot), 0, uintptr(unsafe.Pointer(&ex))); r == 0 {
			return xinputPad{Vendor: ex.Vendor, Product: ex.Product, Version: ex.Version, SubType: ex.SubType, Wireless: ex.Flags&0x0002 != 0, Ex: true}, true
		}
	}
	if xinputCaps != 0 {
		var c caps
		if r, _, _ := syscall.SyscallN(xinputCaps, uintptr(slot), 0, uintptr(unsafe.Pointer(&c))); r == 0 {
			return xinputPad{SubType: c.SubType}, true
		}
	}
	return p, false
}

// ---- the Switch Pro Controller reader ----

var (
	hidPadMu  sync.Mutex
	hidPadNow = map[string]*padState{} // by device path; a pad keeps its place in hidPadOrd while connected
	hidPadOrd []string
)

// hidPadStates is the newest state of each pad being read, in the order they connected.
func hidPadStates() (out []padState) {
	hidPadMu.Lock()
	defer hidPadMu.Unlock()
	for _, path := range hidPadOrd {
		if len(out) == padMax-4 {
			break
		}
		if st := hidPadNow[path]; st != nil {
			out = append(out, *st)
		} else {
			out = append(out, padState{})
		}
	}
	return out
}

// hidPadWatcher looks for pads every two seconds and reads each one found until it goes.
func hidPadWatcher() {
	reading := map[string]bool{}
	var mu sync.Mutex
	for ; ; time.Sleep(2 * time.Second) {
		pads := hidPads()
		rememberHID(pads)
		for _, p := range pads {
			mu.Lock()
			busy := reading[p.Path]
			reading[p.Path] = true
			mu.Unlock()
			if busy {
				continue
			}
			go func(p hidPad) {
				readSwitchPad(p)
				mu.Lock()
				delete(reading, p.Path)
				mu.Unlock()
			}(p)
		}
	}
}

// readSwitchPad reads one pad's reports until it disconnects.
func readSwitchPad(p hidPad) {
	p16, err := windows.UTF16PtrFromString(p.Path)
	if err != nil {
		return
	}
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE)
	canWrite := true
	h, err := windows.CreateFile(p16, windows.GENERIC_READ|windows.GENERIC_WRITE, share, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		canWrite = false
		if h, err = windows.CreateFile(p16, windows.GENERIC_READ, share, nil, windows.OPEN_EXISTING, 0, 0); err != nil {
			return // not openable now: the watcher tries again
		}
	}
	defer windows.CloseHandle(h)
	in, outLen := 64, 49
	var pp uintptr
	if r, _, _ := pHidDGetPreparsedData.Call(uintptr(h), uintptr(unsafe.Pointer(&pp))); r != 0 && pp != 0 {
		var caps [32]uint16
		if r, _, _ := pHidPGetCaps.Call(pp, uintptr(unsafe.Pointer(&caps[0]))); uint32(r) == hidpStatusSuccess {
			if caps[2] > 0 {
				in = int(caps[2])
			}
			if caps[3] > 0 {
				outLen = int(caps[3])
			}
		}
		pHidDFreePreparsedData.Call(pp)
	}
	how := "USB"
	if p.Bluetooth {
		how = "Bluetooth"
	}

	hidPadMu.Lock()
	slot := -1
	for i, path := range hidPadOrd {
		if path == p.Path {
			slot = i
		}
	}
	if slot < 0 {
		hidPadOrd = append(hidPadOrd, p.Path)
		slot = len(hidPadOrd) - 1
	}
	st := &padState{}
	hidPadNow[p.Path] = st
	hidPadMu.Unlock()
	// Windows lists a Bluetooth pad as soon as it is paired and within reach, also while
	// its link is not carrying anything, and such a pad comes and goes every twenty
	// seconds. It counts as connected, and is logged, once it has sent a report.
	alive := false
	defer func() {
		hidPadMu.Lock()
		delete(hidPadNow, p.Path)
		hidPadMu.Unlock()
		if alive {
			logf("pad: Switch Pro Controller disconnected")
		}
	}()
	// The first word from the pad, or a write it takes, shows the link is alive. By
	// Bluetooth an idle pad can stay quiet, so the player light is written as a probe: a
	// live link takes it at once, a dead one sits on it.
	var live atomic.Bool
	var once sync.Once
	isLive := func(how2 string) {
		once.Do(func() {
			alive = true
			live.Store(true)
			logf("pad: Switch Pro Controller connected by %s (version %04x, Eden knows it as %s), %s", how, p.Version, switchProGUID(p), how2)
		})
	}
	if p.Bluetooth {
		go func() {
			wrote := make(chan error, 1)
			go func() {
				if !canWrite {
					wrote <- errors.New("not writable")
					return
				}
				wrote <- switchSetLight(p16, byte(1)<<uint(slot%4), outLen)
			}()
			select {
			case err := <-wrote:
				if err == nil {
					isLive("it took its player light")
				} // refused at once: says nothing about the link either way
			case <-time.After(4 * time.Second): // the write is stuck: only a dead link does that
				if !live.Load() {
					repairSwitchPad()
				}
			}
		}()
	}
	buf := make([]byte, in)
	for {
		var n uint32
		if err := windows.ReadFile(h, buf, &n, nil); err != nil {
			return
		}
		isLive(fmt.Sprintf("first report %x", buf[:min(int(n), 13)]))
		if now, ok := switchReport(buf[:n]); ok {
			hidPadMu.Lock()
			*st = now
			hidPadMu.Unlock()
		}
	}
}

// switchSetLight sets the pad's player light: its lights sweep, as while pairing, until a
// host sets them. It writes through a handle of its own, because Windows runs one
// request at a time on a handle and a write the pad is slow to take would hold up the
// reads.
func switchSetLight(path *uint16, lights byte, size int) error {
	h, err := windows.CreateFile(path, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	var n uint32
	return windows.WriteFile(h, switchLights(0, lights, size), &n, nil)
}
