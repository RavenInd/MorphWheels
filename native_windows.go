package main

import (
	"context"
	"example.com/gachiduo/internal/render"
	"example.com/gachiduo/internal/wheel"
	"fmt"
	"golang.org/x/sys/windows"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"
)

var u = windows.NewLazySystemDLL("user32.dll")
var gdi = windows.NewLazySystemDLL("gdi32.dll")

var userProcedures sync.Map

func userProcedure(name string) *windows.LazyProc {
	if f, ok := userProcedures.Load(name); ok {
		return f.(*windows.LazyProc)
	}
	f, _ := userProcedures.LoadOrStore(name, u.NewProc(name))
	return f.(*windows.LazyProc)
}

//go:uintptrescapes
func user(s string, args ...uintptr) uintptr { x, _, _ := userProcedure(s).Call(args...); return x }

// The UI thread owns one window at a time. A permanent callback must
// never keep an expired overlay and its audio buffers alive on retries.
var currentHandler func(uintptr, uint32, uintptr, uintptr) uintptr
var windowCallback = windows.NewCallback(func(h uintptr, m uint32, w, l uintptr) uintptr {
	if currentHandler != nil {
		return currentHandler(h, m, w, l)
	}
	return user("DefWindowProcW", h, uintptr(m), w, l)
})

type message struct {
	Window  uintptr
	Kind    uint32
	W, L    uintptr
	Tick    uint32
	Pt      point
	Private uint32
}
type class struct {
	Size, Style                                      uint32
	Proc                                             uintptr
	Extra, WinExtra                                  int32
	Instance, Icon, Cursor, Brush, Menu, Name, Small uintptr
}
type bitmap struct {
	Size                                        uint32
	W, H                                        int32
	Planes, Bits                                uint16
	Compression, Image, X, Y, Colors, Important uint32
}
type inputDevice struct {
	Page, Usage uint16
	Flags       uint32
	Window      uintptr
}
type rawKey struct {
	Kind, Size                uint32
	Device, Param             uintptr
	Code, Flags, Reserved, VK uint16
	Message, Extra            uint32
}

func checkDota(win uintptr) string {
	if win == 0 {
		return "NO_FOREGROUND"
	}
	var pid uint32
	user("GetWindowThreadProcessId", win, uintptr(unsafe.Pointer(&pid)))
	h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if e != nil {
		return "PROCESS_UNREADABLE"
	}
	defer windows.CloseHandle(h)
	var name [1024]uint16
	n := uint32(len(name))
	if windows.QueryFullProcessImageName(h, 0, &name[0], &n) != nil {
		return "PROCESS_UNREADABLE"
	}
	if !strings.EqualFold(filepath.Base(windows.UTF16ToString(name[:n])), "dota2.exe") {
		return "NOT_DOTA"
	}
	return ""
}
func winKey(v uintptr) wheel.Key {
	switch v {
	case 0x77:
		return wheel.All
	case 0x79:
		return wheel.Team
	case 0x7a:
		return wheel.Sound
	}
	return 0
}
func gameArea(h uintptr) (rect, bool) {
	var client rect
	var origin point
	if user("GetClientRect", h, uintptr(unsafe.Pointer(&client))) == 0 || user("ClientToScreen", h, uintptr(unsafe.Pointer(&origin))) == 0 {
		return rect{}, false
	}
	return rect{origin.X, origin.Y, origin.X + client.R, origin.Y + client.B}, true
}

func native(ctx context.Context, a *app) error {
	dpi := u.NewProc("SetProcessDpiAwarenessContext")
	if dpi.Find() == nil {
		dpi.Call(^uintptr(3))
	} else {
		user("SetProcessDPIAware")
	}
	if a.overlay {
		restoreDPI := overlayDPI()
		defer restoreDPI()
	}
	appName, _ := windows.UTF16PtrFromString("MorphWheelsWheelLab")
	caption, _ := windows.UTF16PtrFromString(title)
	var hwnd, target uintptr
	var running = true
	var frame []byte
	var visible, painted, inputError bool
	var keyDown [4]bool
	var held [256]bool
	var taskbar uintptr

	var hardware [256]bool
	var manual manualPTT
	defer manual.end()
	physical := func(v uintptr, down bool) {
		if v >= 256 || hardware[v] == down {
			return
		}
		hardware[v] = down
		manual.change(a, v, down)
	}
	if a.st != nil {
		taskbar = user("RegisterWindowMessageW", uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	}

	width, height := a.size()
	info := bitmap{Size: 40, W: int32(width), H: -int32(height), Planes: 1, Bits: 32}
	var frameRect rect
	var bounds gameSurface
	aligned := func() bool {
		if !visible || !painted {
			return false
		}
		actual, ok := windowFrame(hwnd)
		return ok && actual == frameRect && user("IsWindowVisible", hwnd) != 0
	}
	mouse := func() wheel.Point {
		var p point
		if user("GetCursorPos", uintptr(unsafe.Pointer(&p))) == 0 {
			return wheel.Point{X: 9999}
		}
		if a.overlay {
			return frameRect.relative(p)
		}
		var r rect
		if user("ScreenToClient", hwnd, uintptr(unsafe.Pointer(&p))) == 0 || user("GetClientRect", hwnd, uintptr(unsafe.Pointer(&r))) == 0 || r.R <= 0 || r.B <= 0 {
			return wheel.Point{X: 9999}
		}
		return a.point(int(p.X)*width/int(r.R), int(p.Y)*height/int(r.B))
	}
	// Use the same sample for denial and diagnostics. A later foreground
	// query may already have switched back and would mislabel the stop.
	ineligible := func() string {
		front := user("GetForegroundWindow")
		if !a.overlay {
			if hwnd == 0 || front != hwnd {
				return "focus_lost"
			}
			return ""
		}
		if front == 0 || front != target {
			return "focus_lost"
		}
		if a.st != nil && !a.st.matchAllowed() {
			return "match_unconfirmed"
		}
		r, ok := surfaceForGame(front)
		if !ok {
			return "surface_unavailable"
		}
		if r != bounds {
			return "bounds_changed"
		}
		return ""
	}
	eligible := func() bool { return ineligible() == "" }
	handle := func(v uintptr, down bool) {
		if a.st != nil {
			if v >= 256 {
				return
			}
			if v == 27 {
				if down {
					manual.end()
					a.abortFor("escape")
				}
				return
			}
			if vkNames[v] == "" {
				return
			}
			if !down {
				held[v] = false
				if a.trigger != "" && baseVK(a.trigger) == v {
					a.finish(a.trigger, mouse(), eligible() && (a.quickMode || aligned()))
				}
				return
			}
			if held[v] || a.st.leaving() || a.st.paused.Load() {
				return
			}
			hot := shortcut(v)
			if _, ok := a.active.shortcuts[hot]; !ok {
				return
			}
			held[v] = true
			if !a.st.matchAllowed() {
				return
			}
			if a.trigger != "" {
				a.abortFor("second_shortcut")
				return
			}
			front := user("GetForegroundWindow")
			if checkDota(front) != "" {
				return
			}
			r, ok := surfaceForGame(front)
			if !ok {
				return
			}
			pos, reason := r.wheelFrame(int32(width))
			if reason != "" {
				a.st.note(fmt.Sprintf("Для колеса нужен экран от %d × %d. Уменьши колесо в настройках", width, height))
				return
			}
			target = front
			bounds = r
			frameRect = pos
			painted = false
			if eligible() {
				a.begin(hot, mouse())
			}
			return
		}
		if v == 27 && down {
			a.abortFor("escape")
			return
		}
		if !a.overlay && (v == 0x78 || v == 0x7b) {
			if !eligible() {
				a.abortFor("focus_lost")
				return
			}
			if v == 0x78 {
				a.quick(wheel.Team, down)
			} else {
				a.quick(wheel.Sound, down)
			}
			return
		}
		if !a.overlay && down && v == 9 {
			a.swap()
			return
		}
		k := winKey(v)
		if k == 0 {
			return
		}
		if !down {
			if a.overlay && a.g.Active == k && !painted {
				fmt.Println("[SHORT_TAP] Hold the key until the wheel appears.")
			}
			a.up(k, mouse(), eligible() && (!a.overlay || aligned()))
			return
		}
		if a.overlay && a.g.Active == 0 {
			front := user("GetForegroundWindow")
			if reason := checkDota(front); reason != "" {
				fmt.Printf("[INPUT F%d] [%s] Focus the Dota 2 window.\n", v-0x6f, reason)
				return
			}
			fmt.Printf("[INPUT F%d] [DOTA]\n", v-0x6f)
			r, ok := surfaceForGame(front)
			if !ok {
				fmt.Println("[POSITION_ERROR] Cannot read the game area.")
				return
			}
			pos, reason := r.wheelFrame(int32(width))
			if reason != "" {
				fmt.Printf("[%s] %dx%d\n", reason, r.monitor.R-r.monitor.L, r.monitor.B-r.monitor.T)
				return
			}
			target = front
			bounds = r
			frameRect = pos
			fmt.Printf("[CENTER] %dx%d at %d,%d\n", r.monitor.R-r.monitor.L, r.monitor.B-r.monitor.T, frameRect.center().X, frameRect.center().Y)
			painted = false
		}
		if eligible() {
			a.down(k, mouse())
		} else {
			if a.overlay {
				fmt.Println("[FOCUS_CHANGED] Press again in Dota.")
			}
			a.abortFor("focus_lost")
		}
	}
	currentHandler = func(h uintptr, msg uint32, w, l uintptr) uintptr {
		if a.st != nil {
			if uintptr(msg) == taskbar && taskbar != 0 {
				tray(h, 0)
				return 0
			}
			if msg == openEditorMessage {
				if !a.st.leaving() {
					go openPanel(a.st.url)
				}
				return 0
			}
			if msg == 0x8051 {
				switch l & 0xffff {
				case 0x202:
					go openPanel(a.st.url)
				case 0x205:
					menu(h, a.st)
				}
				return 0
			}
		}
		switch msg {
		case 0x10:
			if a.st != nil {
				a.st.requestExit(false)
				return 0
			}
			running = false
			return 0
		case 0x02:
			running = false
			return 0
		case 0x08, 0x007e, 0x0005:
			if msg == 5 && a.overlay {
				break
			}
			reason := "display_changed"
			if msg == 8 {
				reason = "focus_lost"
			}
			a.abortFor(reason)
			if !a.overlay && msg == 8 {
				a.g = wheel.Gesture{}
			}
		case 0x0014:
			return 1
		case 0x000f:
			var ps [128]byte
			dc := user("BeginPaint", h, uintptr(unsafe.Pointer(&ps)))
			if !a.overlay && len(frame) > 0 && dc != 0 {
				var r rect
				user("GetClientRect", h, uintptr(unsafe.Pointer(&r)))
				gdi.NewProc("StretchDIBits").Call(dc, 0, 0, uintptr(r.R), uintptr(r.B), 0, 0, uintptr(width), uintptr(height), uintptr(unsafe.Pointer(&frame[0])), uintptr(unsafe.Pointer(&info)), 0, 0x00CC0020)
				runtime.KeepAlive(frame)
			}
			user("EndPaint", h, uintptr(unsafe.Pointer(&ps)))
			return 0
		case 0x100, 0x104, 0x101, 0x105:
			if !a.overlay && (winKey(w) != 0 || w == 9 || w == 27 || w == 0x78 || w == 0x7b) {
				down := msg == 0x100 || msg == 0x104
				if !down || l&(1<<30) == 0 {
					handle(w, down)
				}
				return 0
			}
		case 0xff:
			if a.overlay {
				var packet struct {
					rawKey
					extra [32]byte
				}
				k := &packet.rawKey
				size := uint32(unsafe.Sizeof(packet))
				n := user("GetRawInputData", l, 0x10000003, uintptr(unsafe.Pointer(&packet)), uintptr(unsafe.Pointer(&size)), unsafe.Offsetof(k.Code))
				if n < unsafe.Sizeof(*k) || n > unsafe.Sizeof(packet) {
					if !inputError {
						inputError = true
						fmt.Println("[INPUT_ERROR] Could not read Raw Input.")
					}
				} else if k.Kind == 0 && a.st != nil {
					// RAWMOUSE.usButtonFlags, 4 bytes after the 24-byte header.
					flags := *(*uint16)(unsafe.Add(unsafe.Pointer(&packet), 28))
					for i, mask := range []uint16{64, 128, 256, 512} {
						if flags&mask != 0 {
							if k.Device != 0 {
								physical(uintptr(5+i/2), i%2 == 0)
							}
							handle(uintptr(5+i/2), i%2 == 0)
						}
					}
				} else if k.Kind == 1 && a.st != nil {
					v := uintptr(k.VK)
					if v == 27 || vkNames[v] != "" {
						if k.Device != 0 {
							physical(v, k.Flags&1 == 0)
						}
						handle(v, k.Flags&1 == 0)
					}
				} else if k.Kind == 1 {
					if winKey(uintptr(k.VK)) != 0 || k.VK == 27 {
						hot := winKey(uintptr(k.VK))
						down := k.Flags&1 == 0
						if hot == 0 || !down || !keyDown[hot] {
							if hot != 0 {
								keyDown[hot] = down
							}
							handle(uintptr(k.VK), down)
						}
					}
				}
			}
		}
		return user("DefWindowProcW", h, uintptr(msg), w, l)
	}
	defer func() { currentHandler = nil }()
	proc := windowCallback
	inst, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	wc := class{Icon: user("LoadIconW", inst, 101), Small: user("LoadImageW", inst, 101, 1, user("GetSystemMetrics", 49), user("GetSystemMetrics", 50), 0x8000), Proc: proc, Instance: inst, Cursor: user("LoadCursorW", 0, 32512), Name: uintptr(unsafe.Pointer(appName))}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if user("RegisterClassExW", uintptr(unsafe.Pointer(&wc))) == 0 {
		return fmt.Errorf("RegisterClassExW")
	}
	defer func() { user("UnregisterClassW", uintptr(unsafe.Pointer(appName)), inst); runtime.KeepAlive(appName) }()
	style, ex := uintptr(0x00ca0000), uintptr(0)
	x, y := uintptr(0x80000000), uintptr(0x80000000)
	sw, sh := width, height
	if a.overlay {
		style = 0x80000000
		ex = 0x080800a8
		x = 0
		y = 0
	} else {
		var area rect
		user("SystemParametersInfoW", 48, 0, uintptr(unsafe.Pointer(&area)), 0)
		if maxH := int(area.B-area.T) - 50; maxH > 0 && maxH < height {
			sw = width * maxH / height
			sh = maxH
		}
		r := rect{R: int32(sw), B: int32(sh)}
		user("AdjustWindowRectEx", uintptr(unsafe.Pointer(&r)), style, 0, ex)
		sw = int(r.R - r.L)
		sh = int(r.B - r.T)
	}
	hwnd = user("CreateWindowExW", ex, uintptr(unsafe.Pointer(appName)), uintptr(unsafe.Pointer(caption)), style, x, y, uintptr(sw), uintptr(sh), 0, 0, inst, 0)
	runtime.KeepAlive(caption)
	runtime.KeepAlive(appName)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW")
	}
	defer user("DestroyWindow", hwnd)
	// Mouse movement can otherwise wake us thousands of times a second
	// on the desktop. Keep keyboard input and the tray message pump alive.
	mouseRegistered := false
	var retryMouse time.Time
	syncMouse := func() {
		want := a.st.game.Load() || a.st.gate == nil
		if want == mouseRegistered || !retryMouse.IsZero() && time.Now().Before(retryMouse) {
			return
		}
		dev := inputDevice{Page: 1, Usage: 2, Flags: 0x100, Window: hwnd}
		if !want {
			dev.Flags = 1
			dev.Window = 0
		} // RIDEV_REMOVE
		if user("RegisterRawInputDevices", uintptr(unsafe.Pointer(&dev)), 1, unsafe.Sizeof(dev)) == 0 {
			if want && retryMouse.IsZero() {
				a.st.note("Windows не зарегистрировала дополнительные клавиши мыши")
			}
			retryMouse = time.Now().Add(5 * time.Second)
			return
		}
		retryMouse = time.Time{}
		mouseRegistered = want
		if !want {
			manual.end()
			held[5], held[6] = false, false
			hardware[5], hardware[6] = false, false
		}
	}
	if a.overlay {
		// Raw Input does not suppress game keys. Optional SendInput lives in desktop_windows.go.
		dev := inputDevice{Page: 1, Usage: 6, Flags: 0x100, Window: hwnd}
		if user("RegisterRawInputDevices", uintptr(unsafe.Pointer(&dev)), 1, unsafe.Sizeof(dev)) == 0 {
			return fmt.Errorf("Raw Input registration failed")
		}
		if a.st != nil {
			canInput := func() bool { return a.inputAllowed() && eligible() && checkDota(target) == "" }
			a.deliver = func(_ wheel.Key, label, bind string) error {
				return deliverChat(hwnd, label, bind, a.active.lib.Options.TextMode == "send", canInput)
			}
			a.ptt = func(key string) (func() error, error) { return startVoice(key, canInput) }
			if tray(hwnd, 0) {
				defer tray(hwnd, 2)
			} else {
				a.st.note("Значок в трее недоступен. Открой настройки повторным запуском.")
			}
			a.st.ready.Store(true)
			a.st.issue.Store("")
		}
		if a.copyPhrase {
			a.onPhrase = func(_ wheel.Key, label string) error { return writePhrase(hwnd, label, eligible) }
			fmt.Println("[COPY] F8 / F10 replace clipboard text. Paste and send manually.")
		}
		fmt.Println("[READY] Focus Dota 2 and hold F10. Keep this console open.")
		fmt.Println("F8 All | F10 Team | F11 Sound | Ctrl+C Exit")
	}
	for running && ctx.Err() == nil {
		if a.st != nil {
			if a.overlay {
				syncMouse()
			}
			if a.st.stopping.Load() {
				manual.end()
			}
			if a.syncLibrary() {
				width, height = a.size()
				manual.end()
				held = [256]bool{}
			}

		}
		var msg message
		for i := 0; i < 100 && user("PeekMessageW", uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) != 0; i++ {
			user("TranslateMessage", uintptr(unsafe.Pointer(&msg)))
			user("DispatchMessageW", uintptr(unsafe.Pointer(&msg)))
		}
		if a.g.Active != 0 || a.cancel != nil || a.trigger != "" {
			if reason := ineligible(); reason != "" {
				if a.overlay {
					fmt.Println("[FOCUS_CHANGED] Overlay cancelled.")
				}
				a.abortFor(reason)
			} else if a.g.Active != 0 {
				// A DPI transition can move the overlay between two paints, even if
				// the cursor has not changed sectors. Recheck before accepting input.
				if a.overlay && visible && !aligned() {
					a.dirty = true
					painted = false
				}
				a.move(mouse())
				if a.g.Active == 0 {
					a.trigger = ""
				}
			}
		}
		if a.st != nil {
			manual.check(a)
		}
		a.poll()
		if a.dirty {
			m := a.draw()
			if m == nil {
				user("ShowWindow", hwnd, 0)
				visible = false
				frame = nil
			} else {
				frame = render.BGRA(m)
				if a.overlay {
					painted = false
					origin := point{frameRect.L, frameRect.T}
					ok := eligible() && paintLayer(hwnd, origin, width, height, frame)
					var actual rect
					if ok {
						actual, ok = showAt(hwnd, frameRect, !visible)
					}
					if a.st != nil {
						a.st.lastPlacement.Store(reportFrame(bounds.monitor, frameRect, actual, ok))
					}
					visible = ok && user("IsWindowVisible", hwnd) != 0
					painted = visible && eligible()
					if !painted {
						user("ShowWindow", hwnd, 0)
						visible = false
						a.abortFor("overlay_unavailable")
						if !ok && a.st != nil {
							a.st.note("Не удалось показать оверлей. Выбор отменён")
						}
					}
				} else {
					if !visible {
						user("ShowWindow", hwnd, 5)
						visible = true
					}
					user("InvalidateRect", hwnd, 0, 0)
					user("UpdateWindow", hwnd)
				}
			}
		}
		if a.g.Active != 0 {
			time.Sleep(time.Millisecond * 4)
		} else {
			if a.overlay && a.cancel == nil && manual.key == 0 && a.trigger == "" {
				// Wake on queued input immediately, even while the overlay is idle.
				wait := uintptr(75)
				if a.st != nil {
					if !a.st.game.Load() {
						wait = 200
					}
					if !visible {
						a.retireDials(time.Now(), a.st.matchAllowed())
					}
				}
				user("MsgWaitForMultipleObjectsEx", 0, 0, wait, 0x04ff, 4)
			} else {
				time.Sleep(12 * time.Millisecond)
			}
		}
	}
	return nil
}
func isMin(h uintptr) bool { return user("IsIconic", h) != 0 }

// UpdateLayeredWindow takes premultiplied BGRA. A color key would make
// every non-key pixel opaque. Keep the training window on its GDI path.
func paintLayer(hwnd uintptr, pos point, w, h int, bgra []byte) bool {
	if w <= 0 || h <= 0 || len(bgra) != w*h*4 {
		return false
	}
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(0)
	if dc == 0 {
		return false
	}
	defer gdi.NewProc("DeleteDC").Call(dc)
	info := bitmap{Size: 40, W: int32(w), H: -int32(h), Planes: 1, Bits: 32}
	var bits unsafe.Pointer
	dib, _, _ := gdi.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 {
		return false
	}
	defer gdi.NewProc("DeleteObject").Call(dib)
	if bits == nil {
		return false
	}
	copy(unsafe.Slice((*byte)(bits), len(bgra)), bgra)
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, dib)
	if old == 0 || old == ^uintptr(0) {
		return false
	}
	defer gdi.NewProc("SelectObject").Call(dc, old)
	dimensions := point{int32(w), int32(h)}
	zero := point{}
	blend := [4]byte{0, 0, 255, 1} // AC_SRC_OVER, constant opacity 255, AC_SRC_ALPHA
	return user("UpdateLayeredWindow", hwnd, 0, uintptr(unsafe.Pointer(&pos)), uintptr(unsafe.Pointer(&dimensions)), dc, uintptr(unsafe.Pointer(&zero)), 0, uintptr(unsafe.Pointer(&blend)), 2) != 0
}
