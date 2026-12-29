// Package wheel contains a platform-independent press, move and release model.
package wheel

import (
	"math"
	"time"
)

const Timeout = 8 * time.Second

func Slot(n int, size, x, y float64) int {
	if n < 1 || n > 10 || !(size > 0) {
		return 0
	}
	r := math.Hypot(x, y) / size
	if !(r > 0.205000001 && r < 0.484999999) {
		return 0
	}
	if n == 1 {
		return 1
	}
	step := 360 / float64(n)
	a := math.Mod(math.Atan2(x, -y)*180/math.Pi+360+step/2, 360)
	frac := math.Mod(a, step)
	if frac < .3 || frac > step-.3 {
		return 0
	}
	return 1 + int(a/step)
}

// StableSlot keeps a narrow angular overlap only during a gesture.
// A radial exit always cancels, including on the release sample.
func StableSlot(n int, size, x, y float64, previous int) int {
	if previous >= 1 && previous <= n && n <= 10 && size > 0 {
		r := math.Hypot(x, y) / size
		if !(r > 0.205000001 && r < 0.484999999) {
			return 0
		}
		step := 360 / float64(n)
		delta := math.Remainder(math.Atan2(x, -y)*180/math.Pi-step*float64(previous-1), 360)
		if math.Abs(delta) <= step/2+2.5 {
			return previous
		}
	}
	return Slot(n, size, x, y)
}

type Key int

const (
	All Key = iota + 1
	Team
	Sound
)

type Point struct{ X, Y float64 }
type Gesture struct {
	held     uint8
	Active   Key
	Selected int
	start    time.Time
	origin   Point
	n        int
	size     float64
}

func (g *Gesture) Down(key Key, n int, size float64, pos Point, now time.Time, ok bool) {
	if key < All || key > Sound {
		return
	}
	bit := uint8(1 << key)
	if g.held&bit != 0 {
		if !ok {
			g.Cancel()
		}
		return
	}
	g.held |= bit
	if !ok || g.held != bit || n < 1 || n > 10 || !(size > 0) {
		g.Cancel()
		return
	}
	g.Active = key
	g.Selected = 0
	g.start = now
	g.origin = pos
	g.n = n
	g.size = size
}
func (g *Gesture) Cancel() { g.Active = 0; g.Selected = 0 }
func (g *Gesture) Move(pos Point, now time.Time, ok bool) {
	if g.Active == 0 {
		return
	}
	if !ok || now.Before(g.start) || now.Sub(g.start) >= Timeout {
		g.Cancel()
		return
	}
	previous := g.Selected
	g.Selected = 0
	if math.Hypot(pos.X-g.origin.X, pos.Y-g.origin.Y) >= 18 {
		g.Selected = StableSlot(g.n, g.size, pos.X, pos.Y, previous)
	}
}
func (g *Gesture) Up(key Key, pos Point, now time.Time, ok bool) int {
	if key < All || key > Sound {
		return 0
	}
	g.held &^= 1 << key
	if !ok {
		g.Cancel()
	}
	if g.Active != key {
		return 0
	}
	g.Move(pos, now, ok)
	result := g.Selected
	g.Cancel()
	return result
}

// Rebase records the first pointer position when a Wayland surface appears.
func (g *Gesture) Rebase(pos Point) { g.origin = pos; g.Selected = 0 }
