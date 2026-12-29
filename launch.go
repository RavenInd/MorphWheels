package main

import (
	"flag"
	"fmt"
)

// Parse the same flags for the executable and the regression tests.
type launchMode struct {
	overlay, trainer bool
}

func bindLaunch(fs *flag.FlagSet, platform string) *launchMode {
	m := new(launchMode)
	fs.BoolVar(&m.overlay, "overlay", platform == "windows", "Dota-only external overlay (default on Windows)")
	fs.BoolVar(&m.trainer, "trainer", false, "open the local practice window")
	return m
}

func (m *launchMode) useOverlay(fs *flag.FlagSet, snapshot bool) (bool, error) {
	if m.trainer && m.overlay {
		explicit := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "overlay" {
				explicit = true
			}
		})
		if explicit {
			return false, fmt.Errorf("choose either -trainer or -overlay")
		}
	}
	return m.overlay && !m.trainer && !snapshot, nil
}

// Windows uses signed desktop coordinates, including on secondary monitors.
type point struct{ X, Y int32 }
type rect struct{ L, T, R, B int32 }

// Place relative to the client area, irrespective of the mouse or window chrome.
func placeWheel(r rect, size int32) (point, string) {
	if size <= 0 || r.R-r.L < size || r.B-r.T < size {
		return point{}, "WINDOW_TOO_SMALL"
	}
	return point{r.L + (r.R-r.L-size)/2, r.T + (r.B-r.T-size)/2}, ""
}
