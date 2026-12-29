package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/wheel"
)

const (
	sampleMic    = "{0.0.1.00000000}.{DEADBEEF-df23-4c66-9327-0889dc73c358}"
	sampleOutput = "{0.0.0.00000000}.{12345678-df23-4c66-9327-0889dc73c358}"
)

func TestMicPreferenceUpgrade(t *testing.T) {
	previous := configuredMic
	defer func() { configuredMic = previous }()
	configuredMic = func() string { return "" }
	s, _ := enabledFixture(t)
	l := s.current.Load().lib
	if !wantsMic(l.Options) || l.Options.MuteHeadphones {
		t.Fatal("legacy default")
	}
	for _, f := range []func(*Preferences){
		func(o *Preferences) { o.ManualSession = true },
		func(o *Preferences) { o.AutoPTT = false },
		func(o *Preferences) { o.Direct = true },
		func(o *Preferences) { o.Output = sampleOutput },
		func(o *Preferences) { o.Virtual = true },
	} {
		o := l.Options
		f(&o)
		if wantsMic(o) {
			t.Fatal("should not take over another route or opt-out")
		}
	}
	for _, id := range []string{sampleOutput, "name", sampleMic + " -extra", sampleMic[:len(sampleMic)-1], "{0.0.1.00000000}.{------------------------------------}"} {
		l.Options.SessionMic = id
		if _, err := compile(l); err == nil {
			t.Fatal(id)
		}
	}
	l.Options.SessionMic = sampleMic
	l.Options.Headphones = sampleMic
	if _, err := compile(l); err == nil {
		t.Fatal("capture endpoint used for playback")
	}
	l.Options.Headphones = sampleOutput
	l.Options.ManualSession, l.Options.MuteHeadphones = true, true
	if err := s.store(l); err != nil {
		t.Fatal(err)
	}
	saved, err := loadLibrary(s.file)
	if err != nil || saved.lib.Options != l.Options {
		t.Fatal("save and restore", err)
	}
}

func TestAutoMicSingleRequest(t *testing.T) {
	s, _ := enabledFixture(t)
	s.gate = &matchGate{}
	s.current.Load().lib.Options.SessionMic = sampleMic
	original := startQuad
	defer func() { startQuad = original }()
	var calls atomic.Int32
	entered := make(chan string, 1)
	release := make(chan struct{})
	startQuad = func(_ *Studio, q *quadRun, action string) error {
		calls.Add(1)
		entered <- action
		<-release
		return errors.New("declined")
	}
	s.webOnly = true
	s.autoMic()
	s.webOnly = false
	s.current.Load().lib.Options.ManualSession = true
	s.autoMic()
	if s.quad.Load() != nil {
		t.Fatal("request despite opt-out")
	}
	s.current.Load().lib.Options.ManualSession = false
	s.autoMic()
	select {
	case id := <-entered:
		if id != "start" {
			t.Fatal(id)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("missing automatic start")
	}
	s.autoMic()
	copy := s.current.Load().lib
	copy.Options.SessionMic = ""
	if s.store(copy) == nil {
		t.Fatal("must snapshot the confirmed device")
	}
	close(release)
	if err := s.waitForMic(); err == nil || err.Error() != "declined" {
		t.Fatal(err)
	}
	if calls.Load() != 1 || s.quad.Load() != nil || s.quadMessage.Load() != "declined" {
		t.Fatal("unexpected retry")
	}
}

func TestClipMonitor(t *testing.T) {
	for _, mode := range []string{"default", "device", "muted", "unplugged", "blocked", "cancelled", "no-stream"} {
		t.Run(mode, func(t *testing.T) {
			s, a := enabledFixture(t)
			q, b := testQuad()
			s.quad.Store(q)
			o := &a.active.lib.Options
			o.Before, o.After = 0, 0
			if mode == "device" {
				o.Headphones = sampleOutput
			}
			o.MuteHeadphones = mode == "muted"
			var calls atomic.Int32
			signaled := make(chan struct{}, 1)
			a.listen = func(ctx context.Context, r audio.Route, pcm []byte) error {
				calls.Add(1)
				if r.Mic != "" || r.Output != o.Headphones || len(pcm) != 9600 || pcm[0] != 80 {
					t.Error("expected same gain-adjusted PCM without live mic", r)
				}
				signaled <- struct{}{}
				if mode == "unplugged" {
					return errors.New("missing playback device")
				}
				if mode == "blocked" || mode == "cancelled" {
					<-ctx.Done()
					return ctx.Err()
				}
				return nil
			}
			a.active.wheels()[len(a.active.wheels())-1].Items[0].Sound[44] = 100
			released := 0
			a.ptt = func(string) (func() error, error) { return func() error { released++; return nil }, nil }
			if !a.begin("F11", wheel.Point{}) {
				t.Fatal("wheel")
			}
			a.finish("F11", wheel.Point{Y: -210}, true)
			id := awaitSeq(t, b)
			time.Sleep(15 * time.Millisecond)
			if calls.Load() != 0 {
				t.Fatal("monitor before capture ready")
			}
			if mode == "no-stream" {
				b.Result.Store(2)
			} else {
				b.Started.Store(id)
				if mode != "muted" {
					select {
					case <-signaled:
					case <-time.After(time.Second):
						t.Fatal("monitor not cued")
					}
				}
				b.Blocks.Store(8)
			}
			if mode == "cancelled" {
				a.abort()
			} else {
				b.Ack.Store(id)
			}
			end := time.Now().Add(1200 * time.Millisecond)
			for released == 0 && time.Now().Before(end) {
				a.poll()
				time.Sleep(5 * time.Millisecond)
			}
			if released != 1 {
				a.abort()
				t.Fatal("local player must not hold PTT")
			}
			a.wg.Wait()
			report := s.lastClip.Load()
			if mode == "no-stream" || mode == "muted" {
				if calls.Load() != 0 {
					t.Fatal("unwanted playback")
				}
			} else if calls.Load() != 1 {
				t.Fatal("duplicate")
			}
			if mode == "cancelled" || mode == "no-stream" {
				if report.Result == "complete" {
					t.Fatal(report)
				}
				return
			}
			if report.Result != "complete" || mode == "unplugged" && report.Monitor != "unavailable" || mode == "muted" && report.Monitor != "off" {
				t.Fatal(report)
			}
		})
	}
}
