package main

// Getting a Switch Pro Controller's Bluetooth link back.
//
// The pad pairs with Windows and works. Once it has slept or been switched off, it
// connects again in a state where Windows lists it and nothing gets through: reads hear
// nothing, a write sits until the link drops about twenty seconds later, and round it
// goes. The known cure is to remove the pad from Windows and pair it again. This file
// does that for the owner, who is at a cabinet with no mouse: Jollycade notices the
// dead link, forgets the pad, and pairs it again when its sync button is held.
//
// It uses the classic Bluetooth calls in bthprops.cpl. Everything is logged with its
// return code, since none of it can be run anywhere but a PC with the pad beside it.

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modBth               = windows.NewLazySystemDLL("bthprops.cpl")
	pBthFindFirstDevice  = modBth.NewProc("BluetoothFindFirstDevice")
	pBthFindNextDevice   = modBth.NewProc("BluetoothFindNextDevice")
	pBthFindDeviceClose  = modBth.NewProc("BluetoothFindDeviceClose")
	pBthRemoveDevice     = modBth.NewProc("BluetoothRemoveDevice")
	pBthAuthenticateEx   = modBth.NewProc("BluetoothAuthenticateDeviceEx")
	pBthSetServiceState  = modBth.NewProc("BluetoothSetServiceState")
	pBthRegisterAuthEx   = modBth.NewProc("BluetoothRegisterForAuthenticationEx")
	pBthUnregisterAuth   = modBth.NewProc("BluetoothUnregisterAuthentication")
	pBthSendAuthResponse = modBth.NewProc("BluetoothSendAuthenticationResponseEx")
	bthHIDService        = windows.GUID{Data1: 0x00001124, Data2: 0x0000, Data3: 0x1000, Data4: [8]byte{0x80, 0x00, 0x00, 0x80, 0x5F, 0x9B, 0x34, 0xFB}}
	errNoBluetooth       = errors.New("This PC has no Bluetooth that Windows can use.")
	errPadNotFound       = errors.New("No Switch Pro Controller answered. Hold the small sync button on its top edge until its lights sweep, then try again.")
	padPairBusy          atomic.Bool
	padPairLastMu        sync.Mutex
	padPairLast          time.Time
	padNotice            = func(msg string, ok bool) {} // shown on the menu; set by the app
)

// BLUETOOTH_DEVICE_INFO
type bthDevice struct {
	Size       uint32
	_          uint32
	Address    uint64
	Class      uint32
	Connected  int32
	Remembered int32
	Authed     int32
	LastSeen   [16]byte
	LastUsed   [16]byte
	Name       [248]uint16
}

// BLUETOOTH_DEVICE_SEARCH_PARAMS
type bthSearch struct {
	Size          uint32
	Authenticated int32
	Remembered    int32
	Unknown       int32
	Connected     int32
	Inquiry       int32
	Timeout       uint8 // in units of 1.28 seconds
	_             [7]byte
	Radio         windows.Handle
}

// BLUETOOTH_AUTHENTICATION_CALLBACK_PARAMS
type bthAuthAsk struct {
	Device       bthDevice
	Method       uint32 // 1 legacy PIN, 3 numeric comparison, 4 passkey shown, 5 passkey typed
	IO           uint32
	Requirements uint32
	Number       uint32
}

// BLUETOOTH_AUTHENTICATE_RESPONSE
type bthAuthAnswer struct {
	Address  uint64
	Method   uint32
	Info     [32]byte // PIN (16 bytes and a length), or a number
	Negative uint8
	_        [3]byte
}

// The sizes Windows expects of these on a 64-bit PC.
var (
	_ [560]byte = [unsafe.Sizeof(bthDevice{})]byte{}
	_ [40]byte  = [unsafe.Sizeof(bthSearch{})]byte{}
	_ [576]byte = [unsafe.Sizeof(bthAuthAsk{})]byte{}
	_ [48]byte  = [unsafe.Sizeof(bthAuthAnswer{})]byte{}
)

func (d *bthDevice) name() string { return windows.UTF16ToString(d.Name[:]) }

// The pad's name in Windows, and its class of device (a gamepad) for one whose name has
// not been read yet during a search.
func isProController(d *bthDevice) bool {
	n := d.name()
	return strings.Contains(n, "Pro Controller") || (n == "" && d.Class&0x1FFF == 0x0508)
}

// bthDevices lists Bluetooth devices: the remembered ones, and with inquiry also those in
// reach that Windows does not know (a search of secs seconds).
func bthDevices(inquiry bool, secs int) (out []bthDevice, err error) {
	if err := modBth.Load(); err != nil {
		return nil, errNoBluetooth
	}
	sp := bthSearch{Authenticated: 1, Remembered: 1, Connected: 1}
	sp.Size = uint32(unsafe.Sizeof(sp))
	if inquiry {
		sp.Unknown, sp.Inquiry = 1, 1
		sp.Timeout = uint8(max(1, min(48, secs*100/128)))
	}
	var d bthDevice
	d.Size = uint32(unsafe.Sizeof(d))
	h, _, e := pBthFindFirstDevice.Call(uintptr(unsafe.Pointer(&sp)), uintptr(unsafe.Pointer(&d)))
	if h == 0 {
		if e == windows.ERROR_NO_MORE_ITEMS {
			return nil, nil
		}
		return nil, fmt.Errorf("Bluetooth search: %v", e)
	}
	defer pBthFindDeviceClose.Call(h)
	for {
		out = append(out, d)
		d = bthDevice{Size: d.Size}
		if r, _, _ := pBthFindNextDevice.Call(h, uintptr(unsafe.Pointer(&d))); r == 0 {
			return out, nil
		}
	}
}

// bthAnswer is called by Windows when a pairing asks a question. A Pro Controller has no
// screen or keys: its pairing only asks for a yes.
var bthAnswer = windows.NewCallback(func(param uintptr, ask *bthAuthAsk) uintptr {
	ans := bthAuthAnswer{Address: ask.Device.Address, Method: ask.Method}
	if ask.Method != 1 { // a number to agree to; a legacy pairing gets an empty PIN
		ans.Info[0], ans.Info[1], ans.Info[2], ans.Info[3] = byte(ask.Number), byte(ask.Number>>8), byte(ask.Number>>16), byte(ask.Number>>24)
	}
	r, _, _ := pBthSendAuthResponse.Call(0, uintptr(unsafe.Pointer(&ans)))
	logf("pad pairing: Windows asked (method %d), answered yes: result %d", ask.Method, r)
	return 1
})

// bthPair pairs with a device in reach and switches its controller service on.
func bthPair(d *bthDevice) error {
	var reg uintptr
	if r, _, _ := pBthRegisterAuthEx.Call(uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&reg)), bthAnswer, 0); r != 0 {
		logf("pad pairing: could not register to answer the pairing: %d", r)
	} else {
		defer pBthUnregisterAuth.Call(reg)
	}
	r, _, _ := pBthAuthenticateEx.Call(0, 0, uintptr(unsafe.Pointer(d)), 0, 2) // no man-in-the-middle protection asked for, bonded
	logf("pad pairing: pairing with %012X: result %d", d.Address, r)
	if r != 0 && r != uintptr(windows.ERROR_NO_MORE_ITEMS) { // "no more items": already paired
		return fmt.Errorf("Windows could not pair with the controller (code %d).", r)
	}
	r, _, _ = pBthSetServiceState.Call(0, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&bthHIDService)), 1)
	logf("pad pairing: switching its controller service on: result %d", r)
	if r != 0 && r != 87 { // 87: it was on already
		return fmt.Errorf("Windows paired with the controller but could not set it up (code %d).", r)
	}
	return nil
}

// pairSwitchPad forgets every Pro Controller Windows remembers and pairs with the one
// whose sync button is being held, looking for up to wait.
func pairSwitchPad(wait time.Duration) error {
	if !padPairBusy.CompareAndSwap(false, true) {
		return errors.New("Already looking for a controller.")
	}
	defer padPairBusy.Store(false)
	defer func() {
		if r := recover(); r != nil {
			logf("pad pairing: %v", r)
		}
	}()
	known, err := bthDevices(false, 0)
	if err != nil {
		return err
	}
	old := map[uint64]bool{}
	for i := range known {
		if d := &known[i]; isProController(d) && d.Name[0] != 0 {
			old[d.Address] = true
			addr := d.Address
			r, _, _ := pBthRemoveDevice.Call(uintptr(unsafe.Pointer(&addr)))
			logf("pad pairing: forgot %q %012X (connected %d): result %d", d.name(), d.Address, d.Connected, r)
		}
	}
	for end := time.Now().Add(wait); time.Now().Before(end); {
		found, err := bthDevices(true, 5)
		if err != nil {
			return err
		}
		for i := range found {
			d := &found[i]
			if d.Remembered != 0 || !(old[d.Address] || isProController(d)) {
				continue
			}
			logf("pad pairing: found %q %012X class %06X", d.name(), d.Address, d.Class)
			return bthPair(d)
		}
	}
	return errPadNotFound
}

// repairSwitchPad is called when a Pro Controller is listed by Windows and its link
// carries nothing. At most once every three minutes.
func repairSwitchPad() {
	padPairLastMu.Lock()
	if time.Since(padPairLast) < 3*time.Minute || padPairBusy.Load() {
		padPairLastMu.Unlock()
		return
	}
	padPairLast = time.Now()
	padPairLastMu.Unlock()
	logf("pad: the Switch Pro Controller is listed by Windows but its link is dead: pairing it again")
	padNotice("The Switch Pro Controller has lost its link. Hold the small sync button on its top edge until its lights sweep.", false)
	if err := pairSwitchPad(60 * time.Second); err != nil {
		logf("pad pairing: %v", err)
		padNotice(err.Error(), false)
		return
	}
	padNotice("Switch Pro Controller connected.", true)
}
