package main

import (
	"math"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// This is drawn in the real window, including during WebView2's nested message
// pump. No separate splash process or additional browser is needed.
const loadingTimer = 0x4d57
const loadingBackground = 0x2b2728 // COLORREF for #28272b

var graphics = windows.NewLazySystemDLL("gdi32.dll")

//go:uintptrescapes
func gd(proc string, args ...uintptr) uintptr {
	v, _, _ := graphics.NewProc(proc).Call(args...)
	return v
}

type loader struct {
	start                 time.Time
	dpi                   int
	logo, font, bg, pink  uintptr
	dc, bitmap, oldBitmap uintptr
}

func (a *loader) px(x int) int32 { return int32((x*a.dpi + 48) / 96) }
func (a *loader) begin(h, inst uintptr, dpi int) {
	a.dpi = dpi
	a.start = time.Now()
	a.bg = gd("CreateSolidBrush", loadingBackground)
	a.pink = gd("CreateSolidBrush", 0xbc98ff)
	a.logo = win("LoadImageW", inst, 101, 1, 256, 256, 0)
	size := -a.px(23)
	a.font = gd("CreateFontW", uintptr(size), 0, 0, 0, 650, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(str("Segoe UI"))))
	screen := win("GetDC", h)
	a.dc = gd("CreateCompatibleDC", screen)
	a.bitmap = gd("CreateCompatibleBitmap", screen, uintptr(a.px(300)), uintptr(a.px(240)))
	win("ReleaseDC", h, screen)
	if a.dc != 0 && a.bitmap != 0 {
		a.oldBitmap = gd("SelectObject", a.dc, a.bitmap)
		gd("SetBkMode", a.dc, 1)
		gd("SetTextColor", a.dc, 0xf9f4fb)
	}
	var animate int32
	if win("SystemParametersInfoW", 0x1042, 0, uintptr(unsafe.Pointer(&animate)), 0) == 0 || animate != 0 {
		win("SetTimer", h, loadingTimer, 40, 0)
	}
}
func (a *loader) end(h uintptr) {
	if a.dpi == 0 {
		return
	}
	win("KillTimer", h, loadingTimer)
	if a.dc != 0 {
		if a.oldBitmap != 0 {
			gd("SelectObject", a.dc, a.oldBitmap)
		}
		gd("DeleteDC", a.dc)
	}
	for _, v := range []uintptr{a.bitmap, a.font, a.pink, a.bg} {
		if v != 0 {
			gd("DeleteObject", v)
		}
	}
	if a.logo != 0 {
		win("DestroyIcon", a.logo)
	}
	*a = loader{}
}
func (a *loader) area(h uintptr) (rect, rect) {
	var bounds rect
	win("GetClientRect", h, uintptr(unsafe.Pointer(&bounds)))
	width, height := a.px(300), a.px(240)
	x, y := (bounds.R-width)/2, (bounds.B-height)/2
	return bounds, rect{x, y, x + width, y + height}
}
func (a *loader) tick(h uintptr) {
	if a.dpi == 0 || win("IsIconic", h) != 0 {
		return
	}
	_, tile := a.area(h)
	win("InvalidateRect", h, uintptr(unsafe.Pointer(&tile)), 0)
}
func (a *loader) paint(h uintptr) {
	var ps [128]byte
	screen := win("BeginPaint", h, uintptr(unsafe.Pointer(&ps)))
	defer win("EndPaint", h, uintptr(unsafe.Pointer(&ps)))
	bounds, tile := a.area(h)
	if a.dc == 0 || a.bitmap == 0 || a.oldBitmap == 0 {
		win("FillRect", screen, uintptr(unsafe.Pointer(&bounds)), a.bg)
		return
	}
	width, height := tile.R-tile.L, tile.B-tile.T
	local := rect{0, 0, width, height}
	win("FillRect", a.dc, uintptr(unsafe.Pointer(&local)), a.bg)
	t := time.Since(a.start).Seconds()
	size := a.px(104) + int32(float64(a.px(5))*math.Sin(t*math.Pi*1.4))
	win("DrawIconEx", a.dc, uintptr((width-size)/2), uintptr(a.px(82)-size/2), a.logo, uintptr(size), uintptr(size), 0, 0, 3)
	line := rect{0, a.px(143), width, a.px(180)}
	oldFont := gd("SelectObject", a.dc, a.font)
	win("DrawTextW", a.dc, uintptr(unsafe.Pointer(str("MorphWheels"))), 11, uintptr(unsafe.Pointer(&line)), 0x25)
	gd("SelectObject", a.dc, oldFont)
	pen := gd("SelectObject", a.dc, gd("GetStockObject", 8))
	brush := gd("SelectObject", a.dc, a.pink)
	for i := 0; i < 3; i++ {
		x := a.px(136 + i*14)
		y := a.px(204) - int32(float64(a.px(4))*math.Sin(t*5-float64(i)))
		r := a.px(3)
		gd("Ellipse", a.dc, uintptr(x-r), uintptr(y-r), uintptr(x+r), uintptr(y+r))
	}
	gd("SelectObject", a.dc, pen)
	gd("SelectObject", a.dc, brush)
	gd("BitBlt", screen, uintptr(tile.L), uintptr(tile.T), uintptr(width), uintptr(height), a.dc, 0, 0, 0x00CC0020)
	gd("ExcludeClipRect", screen, uintptr(tile.L), uintptr(tile.T), uintptr(tile.R), uintptr(tile.B))
	win("FillRect", screen, uintptr(unsafe.Pointer(&bounds)), a.bg)
}
