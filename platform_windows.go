//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func init() { runtime.LockOSThread() }

const isWindows = true

func startDetached(exe string) {
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	cmd.Start()
}

func removeShortcut() {
	os.Remove(filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`, "Jollycade.lnk"))
}

var (
	user32                    = windows.NewLazySystemDLL("user32.dll")
	ntdll                     = windows.NewLazySystemDLL("ntdll.dll")
	pSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	pGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	pBringWindowToTop         = user32.NewProc("BringWindowToTop")
	pShowWindow               = user32.NewProc("ShowWindow")
	pIsIconic                 = user32.NewProc("IsIconic")
	pIsWindowVisible          = user32.NewProc("IsWindowVisible")
	pEnumWindows              = user32.NewProc("EnumWindows")
	pGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	pAttachThreadInput        = user32.NewProc("AttachThreadInput")
	pKeybdEvent               = user32.NewProc("keybd_event")
	pPostMessage              = user32.NewProc("PostMessageW")
	pSetWindowLongPtr         = user32.NewProc("SetWindowLongPtrW")
	pGetWindowLongPtr         = user32.NewProc("GetWindowLongPtrW")
	pGetWindowText            = user32.NewProc("GetWindowTextW")
	pSetWindowPos             = user32.NewProc("SetWindowPos")
	pMonitorFromWindow        = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfo           = user32.NewProc("GetMonitorInfoW")
	pGetWindow                = user32.NewProc("GetWindow")
	pSetFocus                 = user32.NewProc("SetFocus")
	pEnumDisplayMonitors      = user32.NewProc("EnumDisplayMonitors")
	pNtSuspendProcess         = ntdll.NewProc("NtSuspendProcess")
	pNtResumeProcess          = ntdll.NewProc("NtResumeProcess")
	// the menu's window and its view: set once by runUI on its own thread and read from the
	// controller, trackball and pause-menu goroutines, so both are atomic
	uiHWND  atomic.Uintptr
	uiViewP atomic.Pointer[webview2.WebView]
)

const (
	gwlStyle    = ^uintptr(15) // -16
	wsPopup     = 0x80000000
	wsVisible   = 0x10000000
	swRestore   = 9
	swShow      = 5
	wmClose     = 0x0010
	swpFrame    = 0x0020
	swpShow     = 0x0040
	swpNoZOrder = 0x0004

	gwlExStyle    = ^uintptr(19) // -20
	wsExTopmost   = 0x00000008
	hwndTopmost   = ^uintptr(0)                       // -1
	hwndNoTopmost = ^uintptr(1)                       // -2
	swpKeepAsync  = 0x0001 | 0x0002 | 0x0010 | 0x4000 // no size, no move, no activate, asynchronous
)

type rect struct{ L, T, R, B int32 }
type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

func defaultImportFrom() string {
	return filepath.Join(os.Getenv("APPDATA"), "polycade", "emulators")
}

func procAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW: no console flash
}

func runUI(url, dataPath string, fullscreen bool) {
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--autoplay-policy=no-user-gesture-required") // lets the menu tones play when only the control panel is used
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:         false,
		AutoFocus:     true,
		DataPath:      dataPath,
		WindowOptions: webview2.WindowOptions{Title: "Jollycade", Width: 1280, Height: 720, Center: true, IconId: 1}, // 1 = the icon group rsrc writes; without it the taskbar falls back to whatever Windows has cached for this path
	})
	if w == nil {
		logf("could not create the WebView2 window (is the WebView2 runtime installed?)")
		return
	}
	defer w.Destroy()
	hwnd := uintptr(w.Window())
	uiViewP.Store(&w)
	uiHWND.Store(hwnd)
	if fullscreen {
		mon, _, _ := pMonitorFromWindow.Call(hwnd, 1)
		mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
		pSetWindowLongPtr.Call(hwnd, gwlStyle, wsPopup|wsVisible)
		pSetWindowPos.Call(hwnd, 0, uintptr(mi.Monitor.L), uintptr(mi.Monitor.T),
			uintptr(mi.Monitor.R-mi.Monitor.L), uintptr(mi.Monitor.B-mi.Monitor.T), swpFrame|swpShow|swpNoZOrder)
	}
	w.Navigate(url)
	forceForeground(hwnd)
	w.Run()
}

func quitUI() {
	if v := uiViewP.Load(); v != nil {
		(*v).Dispatch(func() { (*v).Terminate() }) // PostQuitMessage must run on the UI thread
	}
}

func forceForeground(h uintptr) {
	if h == 0 {
		return
	}
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		pShowWindow.Call(h, swRestore)
	}
	fg, _, _ := pGetForegroundWindow.Call()
	if fg == h {
		return
	}
	// Windows only lets the foreground thread hand focus away: attach to it, and tap ALT to unlock.
	fgThread, _, _ := pGetWindowThreadProcessId.Call(fg, 0)
	me := uintptr(windows.GetCurrentThreadId())
	attached := false
	if fgThread != 0 && fgThread != me {
		r, _, _ := pAttachThreadInput.Call(me, fgThread, 1)
		attached = r != 0
	}
	pKeybdEvent.Call(0x12, 0, 0, 0)
	pKeybdEvent.Call(0x12, 0, 2, 0)
	pShowWindow.Call(h, swShow)
	pBringWindowToTop.Call(h)
	pSetForegroundWindow.Call(h)
	if attached {
		pAttachThreadInput.Call(me, fgThread, 0)
	}
}

func focusUI() {
	hwnd := uiHWND.Load()
	forceForeground(hwnd)
	if v := uiViewP.Load(); v != nil {
		(*v).Dispatch(func() {
			// hand keyboard focus to the browser child so the gamepad/keys reach the page
			if child, _, _ := pGetWindow.Call(hwnd, 5); child != 0 {
				pSetFocus.Call(child)
			}
		})
	}
}

// One shared EnumWindows callback: Go can only ever create a limited number of these per process.
var (
	enumMu sync.Mutex
	enumFn func(h uintptr) bool
	enumCB = windows.NewCallback(func(h, _ uintptr) uintptr {
		if enumFn != nil && enumFn(h) {
			return 1
		}
		return 0
	})
)

func eachWindow(f func(h uintptr) bool) {
	enumMu.Lock()
	enumFn = f
	pEnumWindows.Call(enumCB, 0)
	enumFn = nil
	enumMu.Unlock()
}

func pidOfWindow(h uintptr) int {
	var p uint32
	pGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&p)))
	return int(p)
}

func windowOfPID(pid int) uintptr {
	var found uintptr
	eachWindow(func(h uintptr) bool {
		if pidOfWindow(h) == pid {
			if v, _, _ := pIsWindowVisible.Call(h); v != 0 {
				found = h
				return false
			}
		}
		return true
	})
	return found
}

func focusProcess(pid int) bool {
	h := windowOfPID(pid)
	if h == 0 {
		return false
	}
	forceForeground(h)
	return true
}

// hasWindow: the process has opened a window that can be seen.
func hasWindow(pid int) bool { return windowOfPID(pid) != 0 }

// foregroundExe is the lower-case file name of the program that owns the
// window in front, or "" when it cannot be told.
func foregroundExe() string {
	fg, _, _ := pGetForegroundWindow.Call()
	if fg == 0 {
		return ""
	}
	return exeOfWindow(fg)
}

// foregroundPID is the process that owns the window in front, or 0.
func foregroundPID() int {
	fg, _, _ := pGetForegroundWindow.Call()
	if fg == 0 {
		return 0
	}
	return pidOfWindow(fg)
}

// exeOfWindow is the lower-case file name of the program that owns a window,
// or "" when it cannot be told.
func exeOfWindow(h uintptr) string {
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pidOfWindow(h)))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(proc)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(proc, 0, &buf[0], &n) != nil {
		return ""
	}
	return strings.ToLower(filepath.Base(windows.UTF16ToString(buf[:n])))
}

// windowTitle is a window's caption, cut at 128 characters.
func windowTitle(h uintptr) string {
	text := make([]uint16, 128)
	pGetWindowText.Call(h, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)))
	return windows.UTF16ToString(text)
}

// firewallAlert finds Windows Defender Firewall's prompt, which Windows shows the
// first time a program at a new path listens on the network. Windows 10 calls it
// "Windows Security Alert" and Windows 11 "Windows Security". The Windows
// Security app and sign-in prompts share the Windows 11 caption, so there the
// window must also belong to pickerhost.exe, which shows the firewall prompt.
// Windows open before the game started are skipped: they are not about it.
// It returns 0 when none is open. Only the English captions are recognised.
func firewallAlert(before map[uintptr]string) uintptr {
	var cands []uintptr
	eachWindow(func(h uintptr) bool {
		if v, _, _ := pIsWindowVisible.Call(h); v == 0 || h == uiHWND.Load() {
			return true
		}
		if _, old := before[h]; old {
			return true
		}
		if t := windowTitle(h); t == "Windows Security Alert" || t == "Windows Security" {
			cands = append(cands, h)
		}
		return true
	})
	var found uintptr
	for _, h := range cands { // outside the enumeration: opening other processes can be slow
		if windowTitle(h) == "Windows Security Alert" || exeOfWindow(h) == "pickerhost.exe" {
			found = h
			break
		}
	}
	return found
}

// visibleWindows lists the visible top-level windows that have a caption, each
// described by its caption and program, for the log.
func visibleWindows() map[uintptr]string {
	out := map[uintptr]string{}
	eachWindow(func(h uintptr) bool {
		if v, _, _ := pIsWindowVisible.Call(h); v != 0 {
			if t := windowTitle(h); t != "" {
				out[h] = t
			}
		}
		return true
	})
	for h, t := range out { // outside the enumeration: opening other processes can be slow
		out[h] = `"` + t + `" (` + exeOfWindow(h) + ")"
	}
	return out
}

// raiseWindow puts another program's window above everything, the full-screen
// game included, and gives it the keyboard.
func raiseWindow(h uintptr) {
	pSetWindowPos.Call(h, hwndTopmost, 0, 0, 0, 0, 0x0001|0x0002) // no size, no move
	forceForeground(h)
}

// minimizeForeground minimizes the window in front when it belongs to one of the named programs
// (lower-case exe names), and says whether it did. The program is checked on the very window that
// gets minimized: by the time this runs, a different one may have come to the front.
func minimizeForeground(exes ...string) bool {
	fg, _, _ := pGetForegroundWindow.Call()
	if fg == 0 || fg == uiHWND.Load() {
		return false
	}
	exe := exeOfWindow(fg)
	for _, want := range exes {
		if exe == want {
			pShowWindow.Call(fg, 6) // SW_MINIMIZE
			return true
		}
	}
	return false
}

func closeProcessWindow(pid int) {
	eachWindow(func(h uintptr) bool {
		if pidOfWindow(h) == pid {
			pPostMessage.Call(h, wmClose, 0, 0)
		}
		return true
	})
}

func ntProc(pid int, p *windows.LazyProc) {
	h, err := windows.OpenProcess(0x0800, false, uint32(pid)) // PROCESS_SUSPEND_RESUME
	if err != nil {
		return
	}
	p.Call(uintptr(h))
	windows.CloseHandle(h)
}

// lowerWindows takes a program's always-on-top windows out of the top layer and returns them.
// The requests are asynchronous, so a program that has stopped responding cannot block us.
func lowerWindows(pid int) []uintptr {
	var out []uintptr
	eachWindow(func(h uintptr) bool {
		if pidOfWindow(h) != pid {
			return true
		}
		vis, _, _ := pIsWindowVisible.Call(h)
		ex, _, _ := pGetWindowLongPtr.Call(h, gwlExStyle)
		if vis != 0 && ex&wsExTopmost != 0 {
			out = append(out, h)
		}
		return true
	})
	for _, h := range out {
		pSetWindowPos.Call(h, hwndNoTopmost, 0, 0, 0, 0, swpKeepAsync)
	}
	return out
}

func raiseWindows(hs []uintptr) {
	for _, h := range hs {
		pSetWindowPos.Call(h, hwndTopmost, 0, 0, 0, 0, swpKeepAsync)
	}
}

func suspendProcess(pid int) { ntProc(pid, pNtSuspendProcess) }
func resumeProcess(pid int)  { ntProc(pid, pNtResumeProcess) }

// padWatcher reports "menu" when the guide button is pressed, or Back+Start are held together.
func padWatcher(cb func(string)) {
	go yokeWatcher()
	var getState uintptr
	for _, name := range []string{"xinput1_4.dll", "xinput1_3.dll"} {
		h, err := windows.LoadLibrary(name)
		if err != nil {
			continue
		}
		if p, err := windows.GetProcAddressByOrdinal(h, 100); err == nil { // XInputGetStateEx: includes the guide button
			getState = p
			break
		}
		if p, err := windows.GetProcAddress(h, "XInputGetState"); err == nil {
			getState = p
			break
		}
	}
	if getState == 0 {
		logf("pad: XInput not available")
	}
	type xstate struct {
		Packet  uint32
		Buttons uint16
		LT, RT  uint8
		LX, LY  int16
		RX, RY  int16
		_       [8]byte
	}
	names := map[uint16]string{0x0001: "Up", 0x0002: "Down", 0x0004: "Left", 0x0008: "Right", 0x0010: "Start", 0x0020: "Back", 0x0040: "L3", 0x0080: "R3", 0x0100: "LB", 0x0200: "RB", 0x0400: "Home", 0x1000: "A", 0x2000: "B", 0x4000: "X", 0x8000: "Y"}
	var present [4]bool
	var seen [padMax]uint16
	held := map[string]*holdState{}
	var guideWas [padMax]bool
	var comboSince [padMax]time.Time
	var comboFired [padMax]bool
	down := map[string]bool{} // what is held this tick: cleared each tick, not made anew
	// feed takes one pad's state for this tick: 0 to 3 are XInput's, the rest pads read another way.
	feed := func(i int, buttons uint16, lt, rt uint8, lx, ly int16) {
		if fresh := buttons &^ seen[i]; fresh != 0 { // log each button the first time it is pressed
			seen[i] |= fresh
			for bit, n := range names {
				if fresh&bit != 0 {
					logf("pad %d: first press of %s", i, n)
				}
			}
		}
		for bit, act := range navBits {
			if buttons&bit != 0 {
				down[act] = true
			}
		}
		if lx < -18000 {
			down["left"] = true
		} else if lx > 18000 {
			down["right"] = true
		}
		if ly > 18000 {
			down["up"] = true
		} else if ly < -18000 {
			down["down"] = true
		}
		if lt > 80 {
			down["pgup"] = true
		}
		if rt > 80 {
			down["pgdn"] = true
		}
		guide := buttons&0x0400 != 0
		if guide && !guideWas[i] {
			cb("menu")
		}
		guideWas[i] = guide
		if buttons&0x0030 == 0x0030 { // Start + Back
			if comboSince[i].IsZero() {
				comboSince[i] = time.Now()
			} else if !comboFired[i] && time.Since(comboSince[i]) > 800*time.Millisecond {
				comboFired[i] = true
				cb("menu")
			}
		} else {
			comboSince[i], comboFired[i] = time.Time{}, false
		}
	}
	gone := func(i int) { guideWas[i], comboFired[i], comboSince[i] = false, false, time.Time{} }
	go hidPadWatcher()
	for tick := 0; ; tick++ {
		time.Sleep(16 * time.Millisecond)
		clear(down)
		for i := 0; i < 4; i++ {
			if getState == 0 {
				break
			}
			if !present[i] && tick%60 != i*15 { // asking about an empty slot is slow: look about once a second
				continue
			}
			var st xstate
			r, _, _ := syscall.SyscallN(getState, uintptr(i), uintptr(unsafe.Pointer(&st)))
			if r != 0 {
				if present[i] {
					present[i] = false
					atomic.AddInt32(&padCount, -1)
					logf("pad %d: disconnected", i)
				}
				gone(i)
				setPad(i, padState{})
				continue
			}
			if !present[i] {
				present[i] = true
				atomic.AddInt32(&padCount, 1)
				logf("pad %d: XInput controller connected", i)
			}
			setPad(i, padState{true, st.Buttons, st.LT, st.RT, st.LX, st.LY})
			feed(i, st.Buttons, st.LT, st.RT, st.LX, st.LY)
		}
		for j, st := range hidPadStates() {
			if i := 4 + j; !st.On {
				gone(i)
			} else {
				feed(i, st.Buttons, st.LT, st.RT, st.LX, st.LY)
			}
		}
		for _, act := range yokeNow() { // the yoke is a joystick, not an XInput controller
			down[act] = true
		}
		now := time.Now()
		for act := range down {
			h := held[act]
			if h == nil {
				held[act] = &holdState{t: now}
				cb("nav:" + act)
			} else if navRepeat[act] {
				wait := 380 * time.Millisecond
				if h.n > 8 {
					wait = 55 * time.Millisecond
				} else if h.n > 0 {
					wait = 110 * time.Millisecond
				}
				if now.Sub(h.t) > wait {
					h.t = now
					h.n++
					cb("nav:" + act)
				}
			}
		}
		for act := range held {
			if !down[act] {
				delete(held, act)
			}
		}
	}
}

type holdState struct {
	t time.Time
	n int
}

// control panel -> UI actions (A green, B red, X blue, Y yellow, LB orange, RB purple, LT/RT white)
var navBits = map[uint16]string{0x0001: "up", 0x0002: "down", 0x0004: "left", 0x0008: "right", 0x1000: "ok", 0x2000: "back", 0x4000: "search", 0x8000: "fav", 0x0100: "prev", 0x0200: "next", 0x0010: "start"}
var navRepeat = map[string]bool{"up": true, "down": true, "left": true, "right": true, "prev": true, "next": true, "pgup": true, "pgdn": true}

func uiIsForeground() bool {
	fg, _, _ := pGetForegroundWindow.Call()
	return fg != 0 && fg == uiHWND.Load()
}

var padCount int32

func padsConnected() int { return int(atomic.LoadInt32(&padCount)) }

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func autostartOn() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	if _, _, err = k.GetStringValue("Jollycade"); err == nil {
		return true
	}
	return legacyRun(k)
}

// legacyRun: before 1.6 the program was called Arcade and its startup entry carried that
// name. An "Arcade" entry that starts this very exe still counts as ours.
func legacyRun(k registry.Key) bool {
	v, _, err := k.GetStringValue("Arcade")
	exe, _ := os.Executable()
	return err == nil && exe != "" && strings.EqualFold(strings.Trim(v, `"`), exe)
}

// fixedDrives lists the roots (C:\) of local hard disks, in drive-letter order.
func fixedDrives() []string {
	var out []string
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, err := windows.UTF16PtrFromString(root)
		if err == nil && windows.GetDriveType(p) == windows.DRIVE_FIXED {
			out = append(out, root)
		}
	}
	return out
}

func setAutostart(on bool) error {
	if on {
		parkPolycadeStartup()
	} else {
		restorePolycadeStartup()
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	old, _ := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if legacyRun(old) { // our own entry under the old name: never leave two
		old.DeleteValue("Arcade")
	}
	old.Close()
	if !on {
		if err := k.DeleteValue("Jollycade"); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	exe, _ := os.Executable()
	return k.SetStringValue("Jollycade", `"`+exe+`"`)
}

// ensureShortcut puts an "Jollycade" entry in the user's Start menu so the app can be found and pinned.
func ensureShortcut() {
	repairParkedRunEntries()
	exe, err := os.Executable()
	if err != nil {
		return
	}
	lnk := filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`, "Jollycade.lnk")
	if exists(lnk) {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := ole.CoInitialize(0); err != nil {
			return
		}
		defer ole.CoUninitialize()
		obj, err := oleutil.CreateObject("WScript.Shell")
		if err != nil {
			logf("shortcut: %v", err)
			return
		}
		defer obj.Release()
		sh, err := obj.QueryInterface(ole.IID_IDispatch)
		if err != nil {
			return
		}
		defer sh.Release()
		v, err := oleutil.CallMethod(sh, "CreateShortcut", lnk)
		if err != nil {
			logf("shortcut: %v", err)
			return
		}
		sc := v.ToIDispatch()
		defer sc.Release()
		oleutil.PutProperty(sc, "TargetPath", exe)
		oleutil.PutProperty(sc, "WorkingDirectory", filepath.Dir(exe))
		oleutil.PutProperty(sc, "Description", "Jollycade")
		if _, err := oleutil.CallMethod(sc, "Save"); err != nil {
			logf("shortcut: %v", err)
		} else {
			logf("shortcut: created %s", lnk)
		}
	}()
	<-done
}

// withShell runs f with a WScript.Shell COM object on a dedicated thread.
func withShell(f func(sh *ole.IDispatch)) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := ole.CoInitialize(0); err != nil {
			return
		}
		defer ole.CoUninitialize()
		obj, err := oleutil.CreateObject("WScript.Shell")
		if err != nil {
			return
		}
		defer obj.Release()
		sh, err := obj.QueryInterface(ole.IID_IDispatch)
		if err != nil {
			return
		}
		defer sh.Release()
		f(sh)
	}()
	<-done
}

func startupDir() string {
	return filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\Startup`)
}
func parkDir() string {
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "backup", "polycade-startup")
}

// isPolycade matches the Polycade app itself. The Windows user is also named "Polycade", so a bare
// "polycade" would match every path under the user profile.
func isPolycade(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, "polyface") || strings.Contains(s, "polycade ags")
}

// repairParkedRunEntries puts back Run entries that version 1.1.0 parked by mistake (anything
// that is not Polycade's own launcher).
func repairParkedRunEntries() {
	ents, _ := os.ReadDir(parkDir())
	for _, e := range ents {
		if !strings.HasPrefix(e.Name(), "run-") || !strings.HasSuffix(e.Name(), ".txt") {
			continue
		}
		p := filepath.Join(parkDir(), e.Name())
		b, err := os.ReadFile(p)
		if err != nil || isPolycade(string(b)) {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(e.Name(), "run-"), ".txt")
		if k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE); err == nil {
			if k.SetStringValue(name, string(b)) == nil {
				os.Rename(p, p+".restored")
				logf("autostart: restored Run entry %q that was parked by mistake", name)
			}
			k.Close()
		}
	}
}

// parkPolycadeStartup moves Polycade's boot entries into C:\Jollycade\backup so they can be put back.
func parkPolycadeStartup() {
	os.MkdirAll(parkDir(), 0o755)
	ents, _ := os.ReadDir(startupDir())
	withShell(func(sh *ole.IDispatch) {
		for _, e := range ents {
			if !strings.EqualFold(filepath.Ext(e.Name()), ".lnk") {
				continue
			}
			p := filepath.Join(startupDir(), e.Name())
			target := ""
			if v, err := oleutil.CallMethod(sh, "CreateShortcut", p); err == nil {
				sc := v.ToIDispatch()
				if t, err := oleutil.GetProperty(sc, "TargetPath"); err == nil {
					target = t.ToString()
				}
				sc.Release()
			}
			if isPolycade(target) || isPolycade(e.Name()) {
				if err := os.Rename(p, filepath.Join(parkDir(), e.Name())); err == nil {
					logf("autostart: moved Polycade startup shortcut %s (target %s) to %s", e.Name(), target, parkDir())
				} else {
					logf("autostart: could not move %s: %v", p, err)
				}
			}
		}
	})
	if k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE); err == nil {
		defer k.Close()
		names, _ := k.ReadValueNames(-1)
		for _, n := range names {
			v, _, err := k.GetStringValue(n)
			if err == nil && n != "Jollycade" && (isPolycade(v) || isPolycade(n)) {
				os.WriteFile(filepath.Join(parkDir(), "run-"+n+".txt"), []byte(v), 0o644)
				k.DeleteValue(n)
				logf("autostart: removed Polycade Run entry %q (saved in %s)", n, parkDir())
			}
		}
	}
}

func restorePolycadeStartup() {
	ents, _ := os.ReadDir(parkDir())
	for _, e := range ents {
		p := filepath.Join(parkDir(), e.Name())
		if strings.EqualFold(filepath.Ext(e.Name()), ".lnk") {
			if os.Rename(p, filepath.Join(startupDir(), e.Name())) == nil {
				logf("autostart: restored Polycade startup shortcut %s", e.Name())
			}
		} else if strings.HasPrefix(e.Name(), "run-") {
			if b, err := os.ReadFile(p); err == nil {
				if k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE); err == nil {
					k.SetStringValue(strings.TrimSuffix(strings.TrimPrefix(e.Name(), "run-"), ".txt"), string(b))
					k.Close()
					os.Rename(p, p+".restored")
				}
			}
		}
	}
}

// ---------- game stores ----------

func regString(k registry.Key, name string) string {
	v, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return v
}

// steamRoot is the folder Steam is installed in, or "".
func steamRoot() string {
	for _, c := range []struct {
		root      registry.Key
		path, val string
	}{{registry.CURRENT_USER, `Software\Valve\Steam`, "SteamPath"}, {registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"}, {registry.LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, "InstallPath"}} {
		k, err := registry.OpenKey(c.root, c.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v := filepath.Clean(filepath.FromSlash(regString(k, c.val)))
		k.Close()
		if v != "." && exists(filepath.Join(v, "steamapps")) {
			return v
		}
	}
	if d := `C:\Program Files (x86)\Steam`; exists(filepath.Join(d, "steamapps")) {
		return d
	}
	return ""
}

// gogInstalled lists what the GOG installers recorded in the registry.
func gogInstalled() []gogEntry {
	var out []gogEntry
	for _, path := range []string{`SOFTWARE\WOW6432Node\GOG.com\Games`, `SOFTWARE\GOG.com\Games`} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		names, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, n := range names {
			g, err := registry.OpenKey(registry.LOCAL_MACHINE, path+`\`+n, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			out = append(out, gogEntry{ID: n, Name: regString(g, "gameName"), Exe: regString(g, "exe"), Dir: regString(g, "path"),
				WorkDir: regString(g, "workingDir"), Args: regString(g, "launchParam"), DependsOn: regString(g, "dependsOn")})
			g.Close()
		}
	}
	return out
}

// storePackages lists the Microsoft Store / Xbox packages registered for this Windows user.
func storePackages() []pcPkg {
	const path = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	names, _ := k.ReadSubKeyNames(-1)
	k.Close()
	var out []pcPkg
	for _, n := range names {
		p, err := registry.OpenKey(registry.CURRENT_USER, path+`\`+n, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		out = append(out, pcPkg{FullName: n, Root: regString(p, "PackageRootFolder"), DisplayName: regString(p, "DisplayName")})
		p.Close()
	}
	return out
}

// shellOpen starts a store game the way a shortcut would.
func shellOpen(target string) error {
	if strings.HasPrefix(target, "shell:") {
		cmd := exec.Command("explorer.exe", target)
		if err := cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
		return nil
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	file, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}

// pidsUnder returns the running programs whose file lives inside any of the folders.
func pidsUnder(dirs []string) []int {
	var pre []string
	for _, d := range dirs {
		if d != "" {
			pre = append(pre, strings.ToLower(strings.TrimRight(filepath.Clean(d), `\`))+`\`)
		}
	}
	if len(pre) == 0 {
		return nil
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	var out []int
	self := uint32(os.Getpid())
	buf := make([]uint16, 1024)
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if pe.ProcessID == 0 || pe.ProcessID == self {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pe.ProcessID)
		if err != nil {
			continue
		}
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
			img := strings.ToLower(windows.UTF16ToString(buf[:n]))
			for _, p := range pre {
				if strings.HasPrefix(img, p) {
					out = append(out, int(pe.ProcessID))
					break
				}
			}
		}
		windows.CloseHandle(h)
	}
	return out
}

func killPID(pid int) {
	if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid)); err == nil {
		windows.TerminateProcess(h, 1)
		windows.CloseHandle(h)
	}
}

// ---------- the marquee display: a second screen, when the cabinet has one ----------

var (
	monMu   sync.Mutex
	monList []monitorInfo
	monCB   = syscall.NewCallback(func(mon, hdc, rc, lparam uintptr) uintptr {
		mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		if r, _, _ := pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); r != 0 {
			monList = append(monList, mi)
		}
		return 1
	})
)

// marqueeMonitor is the first display that is not the primary one.
func marqueeMonitor() (rect, bool) {
	monMu.Lock()
	defer monMu.Unlock()
	monList = monList[:0]
	pEnumDisplayMonitors.Call(0, 0, monCB, 0)
	if len(monList) < 2 {
		return rect{}, false
	}
	for _, m := range monList {
		if m.Flags&1 == 0 { // not MONITORINFOF_PRIMARY
			return m.Monitor, true
		}
	}
	return rect{}, false
}

func hasMarqueeDisplay() bool { _, ok := marqueeMonitor(); return ok }

// startMarquee opens a borderless window that fills the second display and never takes
// the keyboard focus. It runs on its own thread with its own message loop.
func startMarquee(url, dataPath string) bool {
	r, ok := marqueeMonitor()
	if !ok {
		return false
	}
	go func() {
		runtime.LockOSThread()
		w := webview2.NewWithOptions(webview2.WebViewOptions{
			AutoFocus:     false,
			DataPath:      dataPath,
			WindowOptions: webview2.WindowOptions{Title: "Jollycade Marquee", Width: 800, Height: 300, IconId: 1},
		})
		if w == nil {
			logf("marquee: could not create the window")
			return
		}
		defer w.Destroy()
		h := uintptr(w.Window())
		const gwlExStyle = ^uintptr(19)                       // -20
		const exNoActivate, exToolWindow = 0x08000000, 0x0080 // no focus, no taskbar button
		pSetWindowLongPtr.Call(h, gwlExStyle, exNoActivate|exToolWindow)
		pSetWindowLongPtr.Call(h, gwlStyle, wsPopup|wsVisible)
		const swpNoActivate = 0x0010
		pSetWindowPos.Call(h, 0, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), swpFrame|swpShow|swpNoZOrder|swpNoActivate)
		w.Navigate(url)
		w.Run()
	}()
	return true
}

// ---------- the old name ----------
//
// Before 1.6 the program was called Arcade: Arcade.exe, an "Arcade" Start menu entry and an
// "Arcade" startup entry. An install from then is carried over the first time Jollycade.exe
// runs beside the old exe. Nothing is deleted: the old exe and shortcut move to backup\old-name.

// handOffToNewName: started as Arcade.exe (by the old startup entry) with Jollycade.exe
// sitting next to it. Start that one instead.
func handOffToNewName() bool {
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Base(exe), "Arcade.exe") {
		return false
	}
	next := filepath.Join(filepath.Dir(exe), "Jollycade.exe")
	if !exists(next) {
		return false
	}
	startDetached(next)
	return true
}

func migrateOldName() {
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Base(exe), "Jollycade.exe") {
		return
	}
	dir := filepath.Dir(exe)
	old := filepath.Join(dir, "Arcade.exe")
	if k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE); err == nil {
		if v, _, e := k.GetStringValue("Arcade"); e == nil && strings.EqualFold(strings.Trim(v, `"`), old) {
			if k.SetStringValue("Jollycade", `"`+exe+`"`) == nil {
				k.DeleteValue("Arcade")
				logf("rename: startup entry now starts Jollycade.exe")
			}
		}
		k.Close()
	}
	if !exists(old) {
		return
	}
	go func() {
		bk := filepath.Join(dir, "backup", "old-name")
		os.MkdirAll(bk, 0o755)
		stamp := time.Now().Format("20060102-150405")
		for i := 0; i < 15; i++ { // the old exe may still be closing after handing off
			if os.Rename(old, filepath.Join(bk, "Arcade-"+stamp+".exe")) == nil {
				logf("rename: moved the old Arcade.exe to %s", bk)
				break
			}
			time.Sleep(time.Second)
		}
		lnk := filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`, "Arcade.lnk")
		if exists(lnk) && os.Rename(lnk, filepath.Join(bk, "Arcade-"+stamp+".lnk")) == nil {
			logf("rename: moved the old Start menu shortcut to %s", bk)
		}
		ensureShortcut()
	}()
}

// refreshShellIcons asks Windows to drop its cached icons, so the Start menu and search
// show this build's icon and not the one an older build had at the same path.
func refreshShellIcons() {
	const shcneAssocChanged = 0x08000000
	windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify").Call(shcneAssocChanged, 0, 0, 0)
	cmd := exec.Command("ie4uinit.exe", "-show")
	procAttr(cmd)
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

// ---------- trackball and spinner ----------
//
// With the setting on, pointer movement steps through the menus the way the stick does.
// The pointer is put back in the middle of the window after each read, so it never
// runs into the edge of the screen. Only while Jollycade's own window is in front.

type point struct{ X, Y int32 }

func trackballWatcher(on func() bool, cb func(string)) {
	getPos := user32.NewProc("GetCursorPos")
	setPos := user32.NewProc("SetCursorPos")
	getRect := user32.NewProc("GetWindowRect")
	const step = 90 // pixels of travel for one move
	var ax, ay int32
	armed := false
	for {
		time.Sleep(12 * time.Millisecond)
		if !on() || uiHWND.Load() == 0 || !uiIsForeground() {
			armed, ax, ay = false, 0, 0
			time.Sleep(200 * time.Millisecond)
			continue
		}
		var r rect
		if ok, _, _ := getRect.Call(uiHWND.Load(), uintptr(unsafe.Pointer(&r))); ok == 0 {
			continue
		}
		cx, cy := (r.L+r.R)/2, (r.T+r.B)/2
		var p point
		getPos.Call(uintptr(unsafe.Pointer(&p)))
		if armed {
			ax += p.X - cx
			ay += p.Y - cy
		}
		armed = true
		if p.X != cx || p.Y != cy {
			setPos.Call(uintptr(cx), uintptr(cy))
		}
		for ax >= step {
			ax -= step
			cb("nav:right")
		}
		for ax <= -step {
			ax += step
			cb("nav:left")
		}
		for ay >= step {
			ay -= step
			cb("nav:down")
		}
		for ay <= -step {
			ay += step
			cb("nav:up")
		}
	}
}
