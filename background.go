package main

import (
	"strings"
	"time"
	"unicode/utf16"
)

// The Windows watcher scans many unrelated process names. Most are ASCII.
// Keep the full Unicode comparison for the other names, as in D20.
func sameProcessName(name []uint16, target string) bool {
	for i, c := range name {
		if c == 0 {
			return i == len(target)
		}
		if c >= 128 || i < len(target) && target[i] >= 128 {
			n := i
			for n < len(name) && name[n] != 0 {
				n++
			}
			return strings.EqualFold(string(utf16.Decode(name[:n])), target)
		}
		if i >= len(target) {
			return false
		}
		a, b := byte(c), target[i]
		if a != b && (a|32 < 'a' || a|32 > 'z' || a|32 != b|32) {
			return false
		}
	}
	return len(name) == len(target)
}

func watcherInterval(pid uint32, known, legacy bool) time.Duration {
	if !known || legacy && pid == 0 {
		return 140 * time.Millisecond
	}
	if pid == 0 {
		return 500 * time.Millisecond
	}
	return time.Second
}

// Only the event loop touches the dial cache. Keep all five wheels warm
// during a game and short GSI interruptions. After a minute off the map,
// the next opening can rebuild the graphics from the unchanged library.
func (a *app) retireDials(now time.Time, onMap bool) {
	if len(a.cache) == 0 && a.overlayFrame == nil {
		a.idleFrom = time.Time{}
		return
	}
	if onMap || a.g.Active != 0 || a.trigger != "" || a.cancel != nil || a.release != nil {
		a.idleFrom = time.Time{}
		return
	}
	if a.idleFrom.IsZero() {
		a.idleFrom = now
		return
	}
	if now.Sub(a.idleFrom) < time.Minute {
		return
	}
	clear(a.cache)
	clear(a.dial)
	a.overlayFrame = nil
	a.idleFrom = time.Time{}
}
