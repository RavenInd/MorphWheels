package main

import "example.com/gachiduo/internal/wheel"

// Screen coordinates are signed physical pixels, including on outputs left
// of or above the primary display. The monitor rectangle includes the taskbar.
type gameSurface struct{ client, monitor rect }

func (s gameSurface) wheelFrame(size int32) (rect, string) {
	if s.client.R <= s.client.L || s.client.B <= s.client.T {
		return rect{}, "INVALID_GAME"
	}
	p, problem := placeWheel(s.monitor, size)
	if problem != "" {
		return rect{}, "SCREEN_TOO_SMALL"
	}
	return rect{p.X, p.Y, p.X + size, p.Y + size}, ""
}
func (r rect) center() point { return point{r.L + (r.R-r.L)/2, r.T + (r.B-r.T)/2} }
func (r rect) relative(p point) wheel.Point {
	c := r.center()
	return wheel.Point{X: float64(p.X - c.X), Y: float64(p.Y - c.Y)}
}

// Move only the overlay. A stale window must never authorize a sector.
func verifyFrame(want rect, show bool, read func() (rect, bool), place func(rect) bool) (rect, bool) {
	if !show {
		if got, ok := read(); ok && got == want {
			return got, true
		}
	}
	if !place(want) {
		return rect{}, false
	}
	got, ok := read()
	return got, ok && got == want
}

type placementReport struct {
	MonitorWidth  int32 `json:"monitorWidth"`
	MonitorHeight int32 `json:"monitorHeight"`
	Diameter      int32 `json:"diameter"`
	Verified      bool  `json:"verified"`
	OffsetX       int32 `json:"offsetX"`
	OffsetY       int32 `json:"offsetY"`
}

func reportFrame(display, want, got rect, ok bool) *placementReport {
	r := &placementReport{MonitorWidth: display.R - display.L, MonitorHeight: display.B - display.T, Diameter: want.R - want.L, Verified: ok && got == want}
	if got.R > got.L && got.B > got.T {
		a, b := got.center(), display.center()
		r.OffsetX, r.OffsetY = a.X-b.X, a.Y-b.Y
	}
	return r
}
