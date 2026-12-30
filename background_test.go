package main

import (
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"example.com/gachiduo/internal/wheel"
)

func TestWatchCadence(t *testing.T) {
	for _, c := range []struct {
		pid           uint32
		known, legacy bool
		ms            int
	}{{0, true, false, 500}, {0, true, true, 140}, {0, false, false, 140}, {41, true, true, 1000}, {41, true, false, 1000}} {
		if watcherInterval(c.pid, c.known, c.legacy) != time.Duration(c.ms)*time.Millisecond {
			t.Fatal(c)
		}
	}
}
func TestProcessName(t *testing.T) {
	for _, x := range []string{"", "dota2.EXE", "DOTA2.exe", "dota2.exe.exe", "dota2.ex", "dota2", "dota2.EXE\x00old", "Ｄota2.exe", "ſteam.exe", "STEAM.EXE", "🎧", "Микрофон", "dota2Nexe", "dota2\x0eexe"} {
		for _, name := range []string{"dota2.exe", "steam.exe", "микрофон", "🎧"} {
			got := sameProcessName(utf16.Encode([]rune(x)), name)
			before, _, _ := strings.Cut(x, "\x00")
			if got != strings.EqualFold(before, name) {
				t.Fatal(x, name)
			}
		}
	}
}
func TestIdleWheelCache(t *testing.T) {
	s := studioFixture(t)
	l := s.current.Load().lib
	l.Packs = []Profile{profileWithWheels(5)}
	v, e := compile(l)
	if e != nil {
		t.Fatal(e)
	}
	s.current.Store(v)
	a := &app{live: live{st: s}, overlay: true, done: make(chan result, 16)}
	a.syncLibrary()
	for _, r := range v.wheels() {
		if !a.begin(r.Key, wheel.Point{}) || a.draw() == nil {
			t.Fatal(r.Key)
		}
		a.finish(r.Key, wheel.Point{}, true)
	}
	now := time.Now()
	a.retireDials(now, false)
	a.retireDials(now.Add(time.Minute), true)
	a.retireDials(now.Add(2*time.Minute), false)
	a.retireDials(now.Add(179*time.Second), false)
	if len(a.cache) != 5 || a.overlayFrame == nil {
		t.Fatal("evicted warm wheels")
	}
	a.trigger = "F1"
	a.retireDials(now.Add(4*time.Minute), false)
	if len(a.cache) != 5 {
		t.Fatal("evicted during gesture")
	}
	a.trigger = ""
	a.retireDials(now.Add(5*time.Minute), false)
	a.retireDials(now.Add(6*time.Minute), false)
	if len(a.cache) != 0 || len(a.dial) != 0 || a.overlayFrame != nil || !a.idleFrom.IsZero() {
		t.Fatal("pinned idle cache")
	}
	if !a.begin("F3", wheel.Point{}) || a.draw() == nil || a.active != v || len(a.cache) != 1 {
		t.Fatal("failed to redraw")
	}
}
