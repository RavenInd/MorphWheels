// Windows UI runs in its own single-threaded COM apartment. The tray and
// WASAPI stay in the main process and never depend on this window's lifetime.
package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

const prefix = "http://127.0.0.1:47381/#"
const name = "MorphWheels.Studio.0191"

var dll = windows.NewLazySystemDLL("user32.dll")

func str(v string) *uint16 { p, _ := windows.UTF16PtrFromString(v); return p }

//go:uintptrescapes
func win(n string, args ...uintptr) uintptr { r, _, _ := dll.NewProc(n).Call(args...); return r }

type wc struct {
	Size, Style                   uint32
	Proc                          uintptr
	Extra, WinExtra               int32
	Instance, Icon, Cursor, Brush uintptr
	Menu, Name                    *uint16
	Small                         uintptr
}
type msg struct {
	Window  uintptr
	Kind    uint32
	W, L    uintptr
	Tick    uint32
	X, Y    int32
	Private uint32
}
type rect struct{ L, T, R, B int32 }

func current() string {
	dir, e := os.UserConfigDir()
	if e != nil {
		return ""
	}
	b, e := os.ReadFile(filepath.Join(dir, "GachiDuo", "active"))
	if e != nil || len(b) != len(prefix)+48 || !strings.HasPrefix(string(b), prefix) {
		return ""
	}
	if _, e := hex.DecodeString(string(b[len(prefix):])); e != nil {
		return ""
	}
	return string(b)
}
func main() {
	runtime.LockOSThread()
	if len(os.Args) == 2 && (os.Args[1] == "-view" || os.Args[1] == "-fresh-view") {
		if err := view(current(), os.Args[1] == "-fresh-view"); err != nil {
			trace("view failed: " + err.Error())
			os.Exit(12)
		}
		return
	}
	if len(os.Args) != 2 || os.Args[1] != "-window" {
		exe, e := os.Executable()
		if e == nil {
			_ = exec.Command(filepath.Join(filepath.Dir(exe), "MorphWheels.exe")).Start()
		}
		return
	}
	if e := run(); e != nil {
		windows.MessageBox(0, str(e.Error()), str("MorphWheels"), 16)
		os.Exit(1)
	}
}
func run() error {
	url := current()
	if url == "" {
		return errors.New("Сеанс завершён. Запусти MorphWheels заново.")
	}
	lock, e := windows.CreateMutex(nil, false, str(`Local\MorphWheels.Client.0191`))
	if lock != 0 {
		defer windows.CloseHandle(lock)
	}
	if e == windows.ERROR_ALREADY_EXISTS {
		for i := 0; i < 25; i++ {
			if h := win("FindWindowW", uintptr(unsafe.Pointer(str(name))), 0); h != 0 {
				if win("IsIconic", h) != 0 {
					win("ShowWindow", h, 9)
				}
				win("SetForegroundWindow", h)
				return nil
			}
			time.Sleep(80 * time.Millisecond)
		}
		return nil
	}
	if e != nil {
		return e
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	// The supervisor keeps the single-instance mutex while a hung or failed
	// WebView2 process is replaced. Never send the session URL as an argument.
	if dir, e := os.UserCacheDir(); e == nil {
		_ = os.MkdirAll(filepath.Join(dir, "MorphWheels"), 0700)
		_ = os.WriteFile(filepath.Join(dir, "MorphWheels", "client.log"), []byte("MorphWheels 0.22.0\n"), 0600)
	}
	for _, arg := range []string{"-view", "-fresh-view"} {
		if current() != url {
			return nil
		}
		trace("launch " + arg)
		if err := exec.Command(exe, arg).Run(); err == nil {
			return nil
		} else {
			if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 16 {
				return errors.New("Для окна нужен Microsoft Edge WebView2 Runtime. Повтори установку MorphWheels или восстанови WebView2 Evergreen.")
			}
			trace("client " + err.Error())
		}
	}
	return errors.New("Не удалось отобразить интерфейс. Проверь Microsoft Edge WebView2 Runtime и повторно открой MorphWheels. Диагностика сохранена в %LOCALAPPDATA%\\MorphWheels\\client.log")
}

func trace(message string) {
	dir, e := os.UserCacheDir()
	if e != nil {
		return
	}
	if strings.Contains(message, "#") || strings.Contains(message, "127.0.0.1") {
		message = "local navigation error"
	}
	f, e := os.OpenFile(filepath.Join(dir, "MorphWheels", "client.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, time.Now().Format("15:04:05.000"), message)
}

func blackBrush() uintptr {
	h, _, _ := windows.NewLazySystemDLL("gdi32.dll").NewProc("GetStockObject").Call(4)
	return h
}
func view(url string, fresh bool) error {
	if url == "" {
		return nil
	}
	dir, e := os.UserCacheDir()
	if e != nil {
		return e
	}
	base := filepath.Join(dir, "MorphWheels")
	if e = os.MkdirAll(base, 0700); e != nil {
		return e
	}
	win("SetProcessDPIAware")
	app := edge.NewChromium()
	app.DataPath = filepath.Join(base, "Panel-v12")
	// The settings window is a small 2D surface. This flag is private to this
	// WebView and never affects Steam, the game, the overlay or system settings.
	app.AdditionalBrowserArgs = []string{"--disable-gpu"}
	if fresh {
		folder, err := os.MkdirTemp(base, "Recovery-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(folder)
		app.DataPath = folder
		app.AdditionalBrowserArgs = nil
	}
	app.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)
	var loaded atomic.Bool
	var splash loader
	var h uintptr
	var closing atomic.Bool
	watchdog := time.AfterFunc(24*time.Second, func() {
		if closing.Load() {
			os.Exit(0) // User closed the window while Embed was blocked.
		}
		if !loaded.Load() {
			trace("timeout waiting for visible UI")
			os.Exit(13)
		}
	})
	defer watchdog.Stop()
	app.MessageCallback = func(m string, _ *edge.ICoreWebView2, _ *edge.ICoreWebView2WebMessageReceivedEventArgs) {
		switch m {
		case "mw-ui-ready":
			if !closing.Load() && !loaded.Swap(true) {
				if win("IsIconic", h) == 0 {
					app.Resize()
					if err := app.Show(); err != nil {
						trace("show failed")
						os.Exit(14)
					}
					if win("GetForegroundWindow") == h {
						app.Focus()
					}
				}
				splash.end(h)
				watchdog.Stop()
				trace("UI ready")
			}
		case "mw-ui-failed":
			if !loaded.Load() {
				trace("frontend startup failed")
				os.Exit(14)
			}
		}
	}
	app.NavigationCompletedCallback = func(_ *edge.ICoreWebView2, _ *edge.ICoreWebView2NavigationCompletedEventArgs) {
		trace("navigation complete")
	}
	app.ProcessFailedCallback = func(_ *edge.ICoreWebView2, args *edge.ICoreWebView2ProcessFailedEventArgs) {
		kind, err := args.GetProcessFailedKind()
		trace(fmt.Sprintf("process failure %d", kind))
		if err == nil && (kind == edge.COREWEBVIEW2_PROCESS_FAILED_KIND_BROWSER_PROCESS_EXITED || kind == edge.COREWEBVIEW2_PROCESS_FAILED_KIND_RENDER_PROCESS_EXITED) {
			os.Exit(15)
		}
	}
	var ready bool
	var minWidth, minHeight int32
	copySize := windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlMoveMemory")
	proc := windows.NewCallback(func(h, m, w, l uintptr) uintptr {
		switch m {
		case 0x113: // WM_TIMER
			if w == loadingTimer {
				splash.tick(h)
				return 0
			}
		case 0x0f: // WM_PAINT
			if splash.dpi != 0 {
				splash.paint(h)
				return 0
			}
		case 0x14: // WM_ERASEBKGND
			if splash.dpi != 0 {
				return 1
			}
		case 0x24:
			if l != 0 && minWidth > 0 {
				// WM_GETMINMAXINFO, ptMinTrackSize follows three POINTs.
				p := [2]int32{minWidth, minHeight}
				copySize.Call(l+24, uintptr(unsafe.Pointer(&p)), unsafe.Sizeof(p))
				return 0
			}
		case 2:
			splash.end(h)
			ready = false
			win("PostQuitMessage", 0)
			return 0
		case 5:
			if splash.dpi != 0 {
				win("InvalidateRect", h, 0, 0)
			}
			if ready && loaded.Load() {
				if w == 1 {
					_ = app.Hide()
				} else {
					app.Resize()
					_ = app.Show()
				}
			}
		case 3:
			if ready {
				_ = app.NotifyParentWindowPositionChanged()
			}
		case 7:
			if ready && loaded.Load() {
				app.Focus()
			}
		case 0x10:
			closing.Store(true)
			// Let the nested Embed loop finish before destroying its HWND.
			if !ready {
				win("ShowWindow", h, 0)
				splash.end(h)
				return 0
			}
			app.ShuttingDown()
			win("DestroyWindow", h)
			return 0
		}
		return win("DefWindowProcW", h, m, w, l)
	})
	inst, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	c := wc{Icon: win("LoadIconW", inst, 101), Small: win("LoadImageW", inst, 101, 1, win("GetSystemMetrics", 49), win("GetSystemMetrics", 50), 0x8000), Name: str(name), Instance: inst, Proc: proc, Cursor: win("LoadCursorW", 0, 32512), Brush: blackBrush()}
	c.Size = uint32(unsafe.Sizeof(c))
	if win("RegisterClassExW", uintptr(unsafe.Pointer(&c))) == 0 {
		return errors.New("Ошибка регистрации окна MorphWheels")
	}
	var work rect
	if win("SystemParametersInfoW", 48, 0, uintptr(unsafe.Pointer(&work)), 0) == 0 {
		work = rect{0, 0, 1200, 800}
	}
	dx, dy := int(work.R-work.L), int(work.B-work.T)
	dpi := 96
	if fn := dll.NewProc("GetDpiForSystem"); fn.Find() == nil {
		if v, _, _ := fn.Call(); v >= 96 && v <= 480 {
			dpi = int(v)
		}
	}
	minWidth = int32(min(dx, 700*dpi/96))
	minHeight = int32(min(dy, 568*dpi/96))
	width, height := min(dx, 1200*dpi/96), min(dy, 840*dpi/96)
	h = win("CreateWindowExW", 0, uintptr(unsafe.Pointer(c.Name)), uintptr(unsafe.Pointer(str("MorphWheels"))), 0x00cf0000,
		uintptr(int(work.L)+(dx-width)/2), uintptr(int(work.T)+(dy-height)/2), uintptr(width), uintptr(height), 0, 0, inst, 0)
	if h == 0 {
		return errors.New("Ошибка создания окна MorphWheels")
	}
	// Set the two window icons explicitly for the title bar and Alt+Tab.
	for kind, icon := range []uintptr{c.Small, c.Icon} {
		if icon != 0 {
			win("SendMessageW", h, 0x0080, uintptr(kind), icon) // WM_SETICON
		}
	}
	if dark := windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute"); dark.Find() == nil {
		flag := uint32(1)
		dark.Call(h, 20, uintptr(unsafe.Pointer(&flag)), 4)
	}
	splash.begin(h, inst, dpi)
	defer splash.end(h)
	win("ShowWindow", h, 5)
	win("UpdateWindow", h)
	trace("loading window visible")
	if v, e := webviewloader.GetAvailableCoreWebView2BrowserVersionString(""); e != nil || v == "" {
		trace("WebView2 runtime missing")
		os.Exit(16)
	}
	app.SetErrorCallback(func(err error) { trace("WebView2: " + err.Error()) })
	trace("creating WebView2")
	ok := app.Embed(h)
	if closing.Load() {
		return nil
	}
	if !ok {
		return errors.New("Ошибка запуска WebView2")
	}
	settings, e := app.GetSettings()
	if e != nil {
		return e
	}
	_ = settings.PutAreDefaultContextMenusEnabled(false)
	_ = settings.PutAreDevToolsEnabled(false)
	_ = settings.PutIsStatusBarEnabled(false)
	_ = settings.PutAreHostObjectsAllowed(false)
	app.SetBackgroundColour(40, 39, 43, 255)
	app.Init(`for(const key of ['dragover','drop'])addEventListener(key,e=>e.preventDefault());`)
	ready = true
	if err := app.Hide(); err != nil {
		return err
	}
	app.Resize()
	bounds, e := app.GetController().GetBounds()
	if e != nil || bounds == nil || (win("IsIconic", h) == 0 && (bounds.Right <= bounds.Left || bounds.Bottom <= bounds.Top)) {
		return errors.New("invalid WebView2 bounds")
	}
	trace(fmt.Sprintf("controller %dx%d", bounds.Right-bounds.Left, bounds.Bottom-bounds.Top))
	app.Navigate(url)
	go func() {
		for {
			time.Sleep(800 * time.Millisecond)
			if current() != url {
				win("PostMessageW", h, 0x10, 0, 0)
				return
			}
		}
	}()
	var m msg
	for {
		r := win("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		win("TranslateMessage", uintptr(unsafe.Pointer(&m)))
		win("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
	runtime.KeepAlive(app)
	return nil
}
