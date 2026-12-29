package main

import (
	"example.com/gachiduo/internal/wheel"
	"flag"
	"testing"
)

func TestLaunchModes(t *testing.T) {
	for _, tc := range []struct {
		name, os            string
		args                []string
		snapshot, want, bad bool
	}{
		{"double click", "windows", nil, false, true, false},
		{"white", "windows", []string{"-pack", "white"}, false, true, false},
		{"explicit", "windows", []string{"-overlay"}, false, true, false},
		{"practice", "windows", []string{"-trainer"}, false, false, false},
		{"legacy off", "windows", []string{"-overlay=false"}, false, false, false},
		{"snapshot", "windows", nil, true, false, false},
		{"conflict", "windows", []string{"-overlay", "-trainer"}, false, false, true},
		{"linux", "linux", nil, false, false, false},
		{"linux overlay", "linux", []string{"-overlay"}, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := flag.NewFlagSet("GachiDuo", flag.ContinueOnError)
			fs.String("pack", "black", "")
			mode := bindLaunch(fs, tc.os)
			if err := fs.Parse(tc.args); err != nil {
				t.Fatal(err)
			}
			got, e := mode.useOverlay(fs, tc.snapshot)
			if got != tc.want || (e != nil) != tc.bad {
				t.Fatal(got, e)
			}
		})
	}
}

func TestOverlayPosition(t *testing.T) {
	for _, tc := range []struct {
		bounds   rect
		expected point
		code     string
	}{
		{rect{0, 0, 1920, 1080}, point{640, 220}, ""},
		{rect{0, 0, 2560, 1440}, point{960, 400}, ""},
		{rect{1920, 0, 5360, 1440}, point{3320, 400}, ""},
		{rect{-1920, -90, 0, 990}, point{-1280, 130}, ""},
		{rect{100, 30, 740, 670}, point{100, 30}, ""},
		{rect{100, 300, 1381, 1021}, point{420, 340}, ""},
		{rect{0, 0, 639, 900}, point{}, "WINDOW_TOO_SMALL"},
		{rect{0, 0, 900, 639}, point{}, "WINDOW_TOO_SMALL"},
	} {
		p, code := placeWheel(tc.bounds, 640)
		if code != tc.code || p != tc.expected {
			t.Error(tc, p, code)
		}
	}
}

func TestCenteredGesture(t *testing.T) {
	a := testApp(t)
	a.overlay = true
	for _, r := range []rect{{0, 0, 1920, 1080}, {-1920, 0, 0, 1080}, {90, 110, 1371, 831}} {
		o, code := placeWheel(r, 640)
		if code != "" {
			t.Fatal(code)
		}
		local := func(x, y int32) wheel.Point { return a.point(int(x-o.X), int(y-o.Y)) }
		cx, cy := r.L+(r.R-r.L)/2, r.T+(r.B-r.T)/2
		for _, start := range []wheel.Point{local(r.L, r.T), local(r.R-1, r.B-1), local(cx, cy-200)} {
			a.down(wheel.Team, start)
			a.move(start)
			if a.g.Selected != 0 {
				t.Fatal("selection without movement")
			}
			a.move(local(cx, cy))
			a.move(local(cx, cy+210))
			if a.g.Selected != 6 {
				t.Fatal("lower sector")
			}
			a.up(wheel.Team, local(cx, cy), true)
			if a.g.Active != 0 || a.history[0][wheel.Team] != 0 {
				t.Fatal("center must cancel")
			}
		}
	}
}
