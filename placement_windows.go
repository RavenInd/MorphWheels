package main

import "unsafe"

// The native loop runs on the locked main thread. A system-DPI process
// setting selected earlier by a dependency must not virtualize this window.
func overlayDPI() func() {
	proc := u.NewProc("SetThreadDpiAwarenessContext")
	if proc.Find() == nil {
		for _, mode := range []uintptr{^uintptr(3), ^uintptr(2)} {
			if previous, _, _ := proc.Call(mode); previous != 0 {
				return func() { proc.Call(previous) }
			}
		}
	}
	return func() {}
}

func surfaceForGame(h uintptr) (gameSurface, bool) {
	client, ok := gameArea(h)
	if !ok || isMin(h) {
		return gameSurface{}, false
	}
	// MONITOR_DEFAULTTONEAREST, using Dota's HWND (never the mouse).
	monitor := user("MonitorFromWindow", h, 2)
	var info struct {
		Size         uint32
		Screen, Work rect
		Flags        uint32
	}
	info.Size = uint32(unsafe.Sizeof(info))
	if monitor == 0 || user("GetMonitorInfoW", monitor, uintptr(unsafe.Pointer(&info))) == 0 {
		return gameSurface{}, false
	}
	return gameSurface{client: client, monitor: info.Screen}, true
}
func windowFrame(h uintptr) (rect, bool) {
	var actual rect
	ok := user("GetWindowRect", h, uintptr(unsafe.Pointer(&actual))) != 0
	return actual, ok
}
func showAt(h uintptr, frame rect, first bool) (rect, bool) {
	return verifyFrame(frame, first, func() (rect, bool) { return windowFrame(h) }, func(r rect) bool {
		// HWND_TOPMOST with explicit position and dimensions. Do not activate.
		const flags = 0x0010 | 0x0040 | 0x0200
		return user("SetWindowPos", h, ^uintptr(0), uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), flags) != 0
	})
}
