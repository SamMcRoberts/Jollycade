//go:build windows

package main

// Bluetooth Low Energy on Windows, through the WinRT classes Windows itself ships
// (Windows.Devices.Bluetooth). Only what the cabinet lights need: listen for
// advertisements, connect to one device, find one characteristic, write to it.
//
// Every WinRT call is made from one goroutine that keeps its own thread, so the calls
// never land on the window's thread and the WinRT apartment is set up exactly once.
// A panic inside a call is turned into an error: the lights are a nicety, and nothing
// that goes wrong with them may take the menu down.

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	winrt "github.com/saltosystems/winrt-go"
	"github.com/saltosystems/winrt-go/windows/devices/bluetooth"
	"github.com/saltosystems/winrt-go/windows/devices/bluetooth/advertisement"
	gatt "github.com/saltosystems/winrt-go/windows/devices/bluetooth/genericattributeprofile"
	"github.com/saltosystems/winrt-go/windows/foundation"
	"github.com/saltosystems/winrt-go/windows/storage/streams"
	"golang.org/x/sys/windows"
)

func init() { newBLE = func() bleLink { return &winBLE{} } }

type winBLE struct {
	once sync.Once
	jobs chan func()

	// the one connection kept, used only on the worker
	addr uint64
	char uint16
	dev  *bluetooth.BluetoothLEDevice
	ch   *gatt.GattCharacteristic
}

// do runs f on the worker and waits for it.
func (w *winBLE) do(f func() error) (err error) {
	w.once.Do(func() {
		w.jobs = make(chan func())
		go func() {
			runtime.LockOSThread()
			if e := ole.RoInitialize(1); e != nil { // 1: multi-threaded. "Already set up" comes back as an error too.
				logf("ble: RoInitialize: %v", e)
			}
			for j := range w.jobs {
				j()
			}
		}()
	})
	done := make(chan struct{})
	w.jobs <- func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("Bluetooth call failed: %v", r)
			}
		}()
		err = f()
	}
	<-done
	return err
}

// await waits for a WinRT operation to finish.
func await(op *foundation.IAsyncOperation, sig string, d time.Duration) error {
	iid := winrt.ParameterizedInstanceGUID(foundation.GUIDAsyncOperationCompletedHandler, sig)
	done := make(chan foundation.AsyncStatus, 1)
	h := foundation.NewAsyncOperationCompletedHandler(ole.NewGUID(iid), func(_ *foundation.AsyncOperationCompletedHandler, _ *foundation.IAsyncOperation, st foundation.AsyncStatus) {
		select {
		case done <- st:
		default:
		}
	})
	defer h.Release()
	if err := op.SetCompleted(h); err != nil {
		return err
	}
	select {
	case st := <-done:
		if st != foundation.AsyncStatusCompleted {
			return fmt.Errorf("operation ended with status %d", st)
		}
		return nil
	case <-time.After(d):
		return errors.New("timed out")
	}
}

func (w *winBLE) scan(d time.Duration) (devs []bleDevice, err error) {
	err = w.do(func() error {
		watcher, err := advertisement.NewBluetoothLEAdvertisementWatcher()
		if err != nil {
			return err
		}
		defer watcher.Release()
		var mu sync.Mutex
		seen := map[uint64]*bleDevice{}
		iid := winrt.ParameterizedInstanceGUID(foundation.GUIDTypedEventHandler, advertisement.SignatureBluetoothLEAdvertisementWatcher, advertisement.SignatureBluetoothLEAdvertisementReceivedEventArgs)
		h := foundation.NewTypedEventHandler(ole.NewGUID(iid), func(_ *foundation.TypedEventHandler, _, arg unsafe.Pointer) {
			defer func() { recover() }() // this runs on a Windows thread: nothing may escape it
			args := (*advertisement.BluetoothLEAdvertisementReceivedEventArgs)(arg)
			addr, err := args.GetBluetoothAddress()
			if err != nil {
				return
			}
			rssi, _ := args.GetRawSignalStrengthInDBm()
			name := ""
			if adv, err := args.GetAdvertisement(); err == nil && adv != nil {
				name, _ = adv.GetLocalName()
				adv.Release()
			}
			mu.Lock()
			dev := seen[addr]
			if dev == nil {
				dev = &bleDevice{Addr: addr}
				seen[addr] = dev
			}
			dev.RSSI = int(rssi)
			if name = strings.TrimSpace(name); name != "" {
				dev.Name = name
			}
			mu.Unlock()
		})
		defer h.Release()
		tok, err := watcher.AddReceived(h)
		if err != nil {
			return err
		}
		defer watcher.RemoveReceived(tok)
		_ = watcher.SetScanningMode(advertisement.BluetoothLEScanningModeActive) // active: the name is often only in the scan response
		if err := watcher.Start(); err != nil {
			return err
		}
		time.Sleep(700 * time.Millisecond)
		if st, err := watcher.GetStatus(); err == nil && st == advertisement.BluetoothLEAdvertisementWatcherStatusAborted {
			return errors.New("the Bluetooth radio is off or missing")
		}
		time.Sleep(d)
		_ = watcher.Stop()
		mu.Lock()
		for _, dev := range seen {
			if dev.Name != "" {
				devs = append(devs, *dev)
			}
		}
		mu.Unlock()
		return nil
	})
	return devs, err
}

// is16 reports whether u is the Bluetooth UUID for a 16-bit number.
func is16(u syscall.GUID, n uint16) bool {
	return u.Data1 == uint32(n) && u.Data2 == 0 && u.Data3 == 0x1000 && u.Data4 == [8]byte{0x80, 0x00, 0x00, 0x80, 0x5f, 0x9b, 0x34, 0xfb}
}

func (w *winBLE) close() {
	if w.ch != nil {
		w.ch.Release()
		w.ch = nil
	}
	if w.dev != nil {
		_ = w.dev.Close()
		w.dev.Release()
		w.dev = nil
	}
	w.addr = 0
}

// connect finds the device and the characteristic. On the worker.
func (w *winBLE) connect(addr uint64, char uint16) error {
	w.close()
	op, err := bluetooth.BluetoothLEDeviceFromBluetoothAddressAsync(addr)
	if err != nil {
		return err
	}
	defer op.Release()
	if err := await(op, bluetooth.SignatureBluetoothLEDevice, 15*time.Second); err != nil {
		return fmt.Errorf("finding the device: %w", err)
	}
	res, err := op.GetResults()
	if err != nil || res == nil {
		return errors.New("the device is not in range")
	}
	dev := (*bluetooth.BluetoothLEDevice)(res)
	w.dev = dev
	sop, err := dev.GetGattServicesWithCacheModeAsync(bluetooth.BluetoothCacheModeUncached)
	if err != nil {
		w.close()
		return err
	}
	defer sop.Release()
	if err := await(sop, gatt.SignatureGattDeviceServicesResult, 25*time.Second); err != nil {
		w.close()
		return fmt.Errorf("connecting: %w", err)
	}
	p, err := sop.GetResults()
	if err != nil || p == nil {
		w.close()
		return errors.New("connecting: no answer")
	}
	sres := (*gatt.GattDeviceServicesResult)(p)
	defer sres.Release()
	if st, err := sres.GetStatus(); err != nil || st != gatt.GattCommunicationStatusSuccess {
		w.close()
		return fmt.Errorf("connecting: status %d", st)
	}
	svcs, err := sres.GetServices()
	if err != nil {
		w.close()
		return err
	}
	defer svcs.Release()
	n, _ := svcs.GetSize()
	for i := uint32(0); i < n && w.ch == nil; i++ {
		sp, err := svcs.GetAt(i)
		if err != nil || sp == nil {
			continue
		}
		svc := (*gatt.GattDeviceService)(sp)
		w.findChar(svc, char)
		svc.Release()
	}
	if w.ch == nil {
		w.close()
		return fmt.Errorf("the device has no characteristic %04x", char)
	}
	w.addr, w.char = addr, char
	return nil
}

func (w *winBLE) findChar(svc *gatt.GattDeviceService, char uint16) {
	cop, err := svc.GetCharacteristicsWithCacheModeAsync(bluetooth.BluetoothCacheModeUncached)
	if err != nil {
		return
	}
	defer cop.Release()
	if await(cop, gatt.SignatureGattCharacteristicsResult, 15*time.Second) != nil {
		return
	}
	p, err := cop.GetResults()
	if err != nil || p == nil {
		return
	}
	cres := (*gatt.GattCharacteristicsResult)(p)
	defer cres.Release()
	if st, err := cres.GetStatus(); err != nil || st != gatt.GattCommunicationStatusSuccess {
		return // some services (the keyboard kind) are closed to programs
	}
	chars, err := cres.GetCharacteristics()
	if err != nil {
		return
	}
	defer chars.Release()
	n, _ := chars.GetSize()
	for i := uint32(0); i < n; i++ {
		cp, err := chars.GetAt(i)
		if err != nil || cp == nil {
			continue
		}
		c := (*gatt.GattCharacteristic)(cp)
		if u, err := c.GetUuid(); err == nil && is16(u, char) && w.ch == nil {
			w.ch = c
			continue
		}
		c.Release()
	}
}

// send writes one frame. On the worker.
func (w *winBLE) send(p []byte) error {
	if w.ch == nil {
		return errors.New("not connected")
	}
	wr, err := streams.NewDataWriter()
	if err != nil {
		return err
	}
	defer wr.Release()
	if err := wr.WriteBytes(uint32(len(p)), p); err != nil {
		return err
	}
	buf, err := wr.DetachBuffer()
	if err != nil {
		return err
	}
	defer buf.Release()
	opt := gatt.GattWriteOptionWriteWithoutResponse
	if props, err := w.ch.GetCharacteristicProperties(); err == nil && props&gatt.GattCharacteristicPropertiesWriteWithoutResponse == 0 {
		opt = gatt.GattWriteOptionWriteWithResponse
	}
	op, err := w.ch.WriteValueWithOptionAsync(buf, opt)
	if err != nil {
		return err
	}
	defer op.Release()
	if err := await(op, gatt.SignatureGattCommunicationStatus, 6*time.Second); err != nil {
		return fmt.Errorf("writing: %w", err)
	}
	res, err := op.GetResults()
	if err != nil {
		return err
	}
	if st := gatt.GattCommunicationStatus(uintptr(res)); st != gatt.GattCommunicationStatusSuccess {
		return fmt.Errorf("writing: status %d", st)
	}
	return nil
}

func (w *winBLE) write(addr uint64, char uint16, hello func(send func([]byte) error) error, frames [][]byte) error {
	return w.do(func() error {
		if w.ch == nil || w.addr != addr || w.char != char {
			if err := w.connect(addr, char); err != nil {
				return err
			}
			if err := hello(w.send); err != nil {
				w.close()
				return err
			}
		}
		for i, f := range frames {
			if len(f) == 0 {
				continue
			}
			if i > 0 {
				time.Sleep(40 * time.Millisecond) // the controllers drop a command that follows another too closely
			}
			if err := w.send(f); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *winBLE) drop() { _ = w.do(func() error { w.close(); return nil }) }

// ---- HID ----

var (
	modHID                        = windows.NewLazySystemDLL("hid.dll")
	pHidDGetPreparsedData         = modHID.NewProc("HidD_GetPreparsedData")
	pHidDFreePreparsedData        = modHID.NewProc("HidD_FreePreparsedData")
	pHidDGetProductString         = modHID.NewProc("HidD_GetProductString")
	pHidPGetCaps                  = modHID.NewProc("HidP_GetCaps")
	hidInterfaceGUID              = windows.GUID{Data1: 0x4D1E55B2, Data2: 0xF16F, Data3: 0x11CF, Data4: [8]byte{0x88, 0xCB, 0x00, 0x11, 0x11, 0x00, 0x00, 0x30}}
	hidpStatusSuccess      uint32 = 0x00110000
)

// hidDevices lists the HID collections Windows has, without opening any for reading or
// writing: access 0 is enough to ask what a collection is.
func hidDevices() (out []hidDevice) {
	defer func() {
		if r := recover(); r != nil {
			logf("hid: %v", r)
		}
	}()
	paths, err := windows.CM_Get_Device_Interface_List("", &hidInterfaceGUID, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
	if err != nil {
		logf("hid: could not list devices: %v", err)
		return nil
	}
	for _, path := range paths {
		d := hidDevice{ID: strings.ToLower(path)}
		if i := strings.Index(d.ID, "hid#"); i >= 0 {
			d.ID = d.ID[i+4:]
			if j := strings.Index(d.ID, "#"); j >= 0 {
				d.ID = d.ID[:j]
			}
		}
		p, err := windows.UTF16PtrFromString(path)
		if err != nil {
			continue
		}
		h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			d.Err = err.Error()
			out = append(out, d)
			continue
		}
		var name [128]uint16
		if r, _, _ := pHidDGetProductString.Call(uintptr(h), uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name)); r != 0 {
			d.Product = windows.UTF16ToString(name[:])
		}
		var pp uintptr
		if r, _, _ := pHidDGetPreparsedData.Call(uintptr(h), uintptr(unsafe.Pointer(&pp))); r != 0 && pp != 0 {
			var caps [32]uint16 // HIDP_CAPS: usage, usage page, input, output and feature report lengths, then counts
			if r, _, _ := pHidPGetCaps.Call(pp, uintptr(unsafe.Pointer(&caps[0]))); uint32(r) == hidpStatusSuccess {
				d.Usage, d.Page, d.In, d.Out, d.Feature = caps[0], caps[1], caps[2], caps[3], caps[4]
				d.Counts = caps[22:32] // link nodes, then button caps, value caps and data indices for input, output and feature
			}
			pHidDFreePreparsedData.Call(pp)
		} else {
			d.Err = "no description"
		}
		windows.CloseHandle(h)
		out = append(out, d)
	}
	return out
}

// hidIDs lists the paths of the HID collections that are connected, which name each one's vendor
// and product. Nothing is opened.
func hidIDs() []string {
	paths, err := windows.CM_Get_Device_Interface_List("", &hidInterfaceGUID, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
	if err != nil {
		return nil
	}
	return paths
}

// hidPath finds the path of the collection with this id (as hidDevices names it).
func hidPath(id string) (string, error) {
	paths, err := windows.CM_Get_Device_Interface_List("", &hidInterfaceGUID, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
	if err != nil {
		return "", err
	}
	for _, p := range paths {
		if strings.Contains(strings.ToLower(p), "hid#"+strings.ToLower(id)+"#") {
			return p, nil
		}
	}
	return "", errors.New("no such HID collection")
}

func hidOpen(id string, access, flags uint32) (windows.Handle, error) {
	path, err := hidPath(id)
	if err != nil {
		return 0, err
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(p, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, flags, 0)
}

// hidListen reads the input reports a collection sends for the time given. It only
// listens: nothing is written to the device.
func hidListen(id string, d time.Duration, size int) (out []hidReport, err error) {
	h, err := hidOpen(id, windows.GENERIC_READ, windows.FILE_FLAG_OVERLAPPED)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(ev)
	if size < 1 || size > 4096 {
		size = 64
	}
	start := time.Now()
	for len(out) < 2000 {
		left := d - time.Since(start)
		if left <= 0 {
			break
		}
		buf := make([]byte, size)
		ov := windows.Overlapped{HEvent: ev}
		windows.ResetEvent(ev)
		var n uint32
		err := windows.ReadFile(h, buf, &n, &ov)
		if err == windows.ERROR_IO_PENDING {
			if w, _ := windows.WaitForSingleObject(ev, uint32(left/time.Millisecond)+1); w != windows.WAIT_OBJECT_0 {
				windows.CancelIoEx(h, &ov)
				windows.GetOverlappedResult(h, &ov, &n, true) // wait for the cancel to land before buf goes away
				break
			}
			err = windows.GetOverlappedResult(h, &ov, &n, false)
		}
		if err != nil {
			return out, err
		}
		out = append(out, hidReport{Ms: int(time.Since(start) / time.Millisecond), Hex: fmt.Sprintf("%x", buf[:n])})
	}
	return out, nil
}

var pHidDGetInputReport = modHID.NewProc("HidD_GetInputReport")
var pHidDGetFeature = modHID.NewProc("HidD_GetFeature")

// hidGet asks a collection for its current input report (or feature report), a read.
func hidGet(id string, reportID byte, size int, feature bool) ([]byte, error) {
	h, err := hidOpen(id, windows.GENERIC_READ|windows.GENERIC_WRITE, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	if size < 2 || size > 4096 {
		size = 64
	}
	buf := make([]byte, size)
	buf[0] = reportID
	proc := pHidDGetInputReport
	if feature {
		proc = pHidDGetFeature
	}
	if r, _, e := proc.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); r == 0 {
		return nil, e
	}
	return buf, nil
}

// hidSend writes one output report: the report number first, then the data.
func hidSend(id string, data []byte) error {
	h, err := hidOpen(id, windows.GENERIC_READ|windows.GENERIC_WRITE, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	var n uint32
	return windows.WriteFile(h, data, &n, nil)
}
