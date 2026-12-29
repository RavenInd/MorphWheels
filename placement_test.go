package main

import (
	"example.com/gachiduo/internal/wheel"
	"testing"
)

func TestMonitorCenteredOverlay(t *testing.T) {
	displays := []rect{
		{0, 0, 1920, 1080}, {-2560, -300, 0, 1140}, {1920, 10, 5360, 1450},
		{0, -2160, 3840, 0}, {-1919, 0, 0, 1079}, {0, 0, 1280, 1024},
	}
	for _, d := range displays {
		for _, client := range []rect{d, {d.L + 17, d.T + 34, d.R - 121, d.B - 78}, {d.L - 140, d.T - 100, d.R - 500, d.B - 280}} {
			s := gameSurface{client: client, monitor: d}
			for size := int32(480); size <= 800; size += 16 {
				r, reason := s.wheelFrame(size)
				if reason != "" || r.R-r.L != size || r.B-r.T != size || r.L < d.L || r.R > d.R || r.T < d.T || r.B > d.B {
					t.Fatal(d, client, size, r, reason)
				}
				x := d.L + (d.R-d.L)/2
				y := d.T + (d.B-d.T)/2
				if r.L+size/2 != x || r.T+size/2 != y || r.relative(point{x, y}) != (wheel.Point{}) {
					t.Fatal(d, r)
				}
				for _, key := range []wheel.Key{wheel.Team, wheel.All, wheel.Sound} {
					if p := r.relative(point{x, y - size/3}); wheel.Slot(10, float64(size), p.X, p.Y) != 1 {
						t.Fatal(key, "north", d, r)
					}
					if p := r.relative(point{x, y + size/3}); wheel.Slot(10, float64(size), p.X, p.Y) != 6 {
						t.Fatal(key, "south", d, r)
					}
				}
				m := reportFrame(d, r, r, true)
				if !m.Verified || m.OffsetX != 0 || m.OffsetY != 0 {
					t.Fatal(m)
				}
			}
		}
	}
	if _, code := (gameSurface{displays[0], rect{0, 0, 1366, 768}}).wheelFrame(800); code != "SCREEN_TOO_SMALL" {
		t.Fatal(code)
	}
	if _, code := (gameSurface{rect{}, displays[0]}).wheelFrame(480); code != "INVALID_GAME" {
		t.Fatal(code)
	}
}
func TestOverlayActualPosition(t *testing.T) {
	want := rect{-1568, 432, -992, 1008}
	actual := rect{0, 0, 640, 640}
	moves := 0
	read := func() (rect, bool) { return actual, true }
	place := func(r rect) bool { moves++; actual = r; return true }
	for _, first := range []bool{true, false, false} {
		got, ok := verifyFrame(want, first, read, place)
		if !ok || got != want || moves != 1 {
			t.Fatal("first paint or stable repaint", got, moves)
		}
	}
	actual.L += 120
	actual.R += 120
	if got, ok := verifyFrame(want, false, read, place); !ok || got != want || moves != 2 {
		t.Fatal("correction", got, moves)
	}
	actual.T -= 18
	actual.B -= 18
	if got, ok := verifyFrame(want, false, read, func(rect) bool { return true }); ok || got == want {
		t.Fatal("unconfirmed move accepted")
	}
	if _, ok := verifyFrame(want, true, read, func(rect) bool { return false }); ok {
		t.Fatal("position failure accepted")
	}
	if _, ok := verifyFrame(want, true, func() (rect, bool) { return want, false }, place); ok {
		t.Fatal("read failure accepted")
	}
}
