package main

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/wheel"
)

func TestRepeatCancellationAndAudioLoss(t *testing.T) {
	s, a := enabledFixture(t)
	a.active.lib.Options.Before = 0
	a.active.lib.Options.Interval = 0
	var down, up int
	a.ptt = func(string) (func() error, error) { down++; return func() error { up++; return nil }, nil }
	// Exercise repeated in-flight aborts and explicit device failures without
	// generating input, playing a clip, or touching any real device.
	deviceLost := errors.New("simulated disconnect")
	a.play = func(context.Context, audio.Route, []byte) error { return deviceLost }
	start := runtime.NumGoroutine()
	for i := 0; i < 2000; i++ {
		if !a.begin("F11", wheel.Point{}) {
			t.Fatal(i)
		}
		a.finish("F11", wheel.Point{Y: -210}, true)
		if i%2 == 0 {
			a.abort()
		}
		a.wg.Wait()
		// Inspect completions here so expected simulated failures do not flood stderr.
		select {
		case result := <-a.done:
			if result.id == a.serial {
				if !errors.Is(result.err, deviceLost) {
					t.Fatal(result.err)
				}
				a.cancel = nil
				a.releaseVoice("complete", result.err)
			}
		default:
		}
		a.abort()
		if down != i+1 || up != down || s.playing.Load() || a.release != nil || a.cancel != nil || len(a.done) != 0 {
			t.Fatalf("cycle %d held PTT or lost completion", i)
		}
	}
	t.Logf("cycles %d, releases %d, goroutines %d -> %d", down, up, start, runtime.NumGoroutine())
}
func TestRepeatedPreviewAndDiagnostics(t *testing.T) {
	s, a := enabledFixture(t)
	for i := 0; i < 10000; i++ {
		if !a.begin("F11", wheel.Point{}) {
			t.Fatal(i)
		}
		a.move(wheel.Point{Y: -180})
		if i%100 == 0 && a.draw() == nil {
			t.Fatal("missing frame")
		}
		a.finish("F11", wheel.Point{}, true)
		if a.g.Active != 0 || a.trigger != "" || s.playing.Load() || a.release != nil || len(a.cache) != 1 {
			t.Fatal(i)
		}
		s.logbook.add(usage{Seconds: int64(i) * 30})
	}
	if len(s.logbook.samples) != 121 || s.drawStats.snapshot()["count"] != 100 {
		t.Fatal("invalid metrics retention")
	}
	s.drawStats.add(time.Second)
	if s.drawStats.snapshot()["over16ms"] < 1 {
		t.Fatal("slow frame not counted")
	}
}
func TestMonitorPositionsAndScale(t *testing.T) {
	for _, origin := range []point{{-3840, -1080}, {2560, 0}, {0, -1440}, {0, 0}} {
		for _, scale := range []int32{100, 125, 150, 175, 200} {
			w, h := 1920*scale/100+1, 1080*scale/100
			for size := int32(480); size <= 800; size += 16 {
				p, problem := placeWheel(rect{origin.X, origin.Y, origin.X + w, origin.Y + h}, size)
				if problem != "" || p.X+size/2 != origin.X+w/2 || p.Y+size/2 != origin.Y+h/2 {
					t.Fatalf("%v %d %v", origin, scale, p)
				}
			}
		}
	}
}
