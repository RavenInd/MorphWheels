package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/wheel"
)

func enabledFixture(t *testing.T) (*Studio, *app) {
	t.Helper()
	s := studioFixture(t)
	l := s.current.Load().lib
	l.Options.TextMode = "send"
	l.Options.AutoPTT = true
	l.Options.LocalPTT = true
	l.Options.InputConfirmed = true
	l.Packs[0].Wheels = append(l.Packs[0].Wheels,
		Ring{Kind: "all", Name: "Все", Enabled: true, Key: "F8", Items: []Entry{{Text: "Hello"}, {Text: " /bad"}}},
		Ring{Kind: "sound", Name: "Клип", Enabled: true, Key: "F11", Items: []Entry{{Label: "Проверка", Sound: audio.Wave(make([]byte, 9600)), Gain: 100}}})
	if err := s.store(l); err != nil {
		t.Fatal(err)
	}
	x, err := loadLibrary(s.file)
	if err != nil {
		t.Fatal(err)
	}
	if !x.lib.Options.AutoPTT || x.lib.Options.TextMode != "send" || !x.lib.Options.LocalPTT {
		t.Fatal("lost preferences")
	}
	s.current.Store(x)
	a := &app{live: live{st: s}, overlay: true, done: make(chan result, 16)}
	a.syncLibrary()
	return s, a
}
func TestGlobalChatRelease(t *testing.T) {
	s, a := enabledFixture(t)
	count := 0
	a.deliver = func(k wheel.Key, text, bind string) error {
		if k != wheel.All || bind != "SHIFT+ENTER" || text != "Hello" {
			t.Fatal(k, bind, text)
		}
		count++
		return nil
	}
	for _, ok := range []bool{false, true} {
		if !a.begin("F8", wheel.Point{}) {
			t.Fatal("start")
		}
		if count != 0 {
			t.Fatal("sent before release")
		}
		a.finish("F8", wheel.Point{Y: -210}, ok)
	}
	if count != 1 {
		t.Fatal("wrong send count", count)
	}
	a.finish("F8", wheel.Point{Y: -210}, true)
	a.perform(wheel.All, 2)
	s.pause(true)
	a.perform(wheel.All, 1)
	if count != 1 {
		t.Fatal("sent command or duplicate")
	}
	for _, line := range []string{"\n", "/cmd", "  /cmd", "test\rnext", "text\u2028line", "A\x00B"} {
		if safeChat(line) {
			t.Fatal(line)
		}
	}
}
func TestVoiceStopsOnce(t *testing.T) {
	for _, mode := range []string{"cancel", "focus_lost", "escape", "pause", "timeout", "failed", "end", "lost match", "key changed"} {
		t.Run(mode, func(t *testing.T) {
			s, a := enabledFixture(t)
			down, up := 0, 0
			a.ptt = func(key string) (func() error, error) {
				if key != "MOUSE4" {
					t.Fatal(key)
				}
				down++
				return func() error { up++; return nil }, nil
			}
			start := make(chan struct{})
			a.play = func(ctx context.Context, r audio.Route, raw []byte) error {
				close(start)
				if mode == "failed" {
					return errors.New("simulated")
				}
				if mode == "end" {
					return nil
				}
				<-ctx.Done()
				return ctx.Err()
			}
			if !a.begin("F11", wheel.Point{}) {
				t.Fatal("no voice wheel")
			}
			a.finish("F11", wheel.Point{}, true)
			if down != 0 {
				t.Fatal("center enabled mic")
			}
			if !a.begin("F11", wheel.Point{}) {
				t.Fatal("no voice wheel")
			}
			a.finish("F11", wheel.Point{Y: -210}, true)
			if down != 1 || up != 0 {
				t.Fatal("not held")
			}
			select {
			case <-start:
			case <-time.After(2 * time.Second):
				t.Fatal("missing audio")
			}
			switch mode {
			case "cancel":
				a.abort()
			case "focus_lost", "escape":
				a.abortFor(mode)
			case "pause":
				s.pause(true)
				a.syncLibrary()
			case "timeout":
				a.deadline = time.Now().Add(-time.Second)
				a.syncLibrary()
			case "lost match":
				s.gate = &matchGate{}
				a.syncLibrary()
			case "key changed":
				k := *s.bindings.Load()
				k.TeamPTT = "G"
				s.bindings.Store(&k)
				a.syncLibrary()
			}
			if mode != "end" && mode != "failed" && up != 1 {
				a.abort()
				t.Fatal("late cancellation")
			}
			a.wg.Wait()
			a.poll()
			if up != 1 || s.playing.Load() {
				t.Fatal("PTT stuck")
			}
			a.abort()
			a.poll()
			want := map[string]string{"cancel": "stop", "focus_lost": "focus_lost", "escape": "escape", "pause": "paused", "timeout": "timeout", "lost match": "match_unconfirmed", "key changed": "settings_changed"}[mode]
			if r := s.lastClip.Load(); want != "" && (r == nil || r.Result != "cancelled" || r.CancelReason != want || r.Stage != "transfer") {
				t.Fatal(r)
			}
			if up != 1 {
				t.Fatal("released twice")
			}
		})
	}
}
func TestInputConflict(t *testing.T) {
	s, _ := enabledFixture(t)
	for _, key := range []string{"F11", "MOUSE5", "ENTER", "ALT+F9"} {
		l := s.current.Load().lib
		l.Options.VoiceKey = key
		if s.store(l) == nil {
			t.Fatal("PTT conflict", key)
		}
	}
	for _, key := range []string{"F8", "ENTER", "CTRL+A", "MOUSE4"} {
		l := s.current.Load().lib
		l.Options.AllKey = key
		if s.store(l) == nil {
			t.Fatal("chat conflict", key)
		}
	}
}

func TestFailedPTTReleaseReportedOnce(t *testing.T) {
	s, a := enabledFixture(t)
	calls := 0
	a.release = func() error { calls++; return context.Canceled }
	a.pttDown = time.Now()
	a.clip = clipReport{Route: "microphone"}
	a.releaseVoice("complete", nil)
	a.releaseVoice("complete", nil)
	if last := s.lastClip.Load(); calls != 1 || last == nil || !last.ReleaseFailed || last.Result != "complete" {
		t.Fatal(calls, last)
	}
}
