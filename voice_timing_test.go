package main

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/dotakeys"
	"example.com/gachiduo/internal/wheel"
)

func TestAutoPreset(t *testing.T) {
	s := studioFixture(t)
	x, err := loadLibrary(s.file)
	if err != nil {
		t.Fatal(err)
	}
	o := x.lib.Options
	k := withDefaults(dotakeys.Keys{}, o)
	if !activePreset(o) || !o.LocalPTT || k.TeamChat != "ENTER" || k.AllChat != "SHIFT+ENTER" || k.TeamPTT != "" {
		t.Fatal(o, k)
	}
	s.current.Store(x)
	s.bindings.Store(&dotakeys.Keys{})
	if err = s.store(x.lib); err != nil {
		t.Fatal("missing game bind blocked editing", err)
	}
	for _, manual := range []bool{true, false} {
		l := s.current.Load().lib
		l.Options = Preferences{TextMode: "local", GameSetup: manual, Volume: 63, Output: "custom"}
		if err = saveLibrary(s.file, l); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(s.file)
		loaded, err := loadLibrary(s.file)
		if err != nil {
			t.Fatal(err)
		}
		after, _ := os.ReadFile(s.file)
		o := loaded.lib.Options
		if activePreset(o) == manual || o.LocalPTT || o.AutoPTT == manual || o.Output != "custom" || o.Volume != 63 || string(before) != string(after) {
			t.Fatal(o)
		}
	}
}
func TestMinimumDurationPTT(t *testing.T) {
	for _, mode := range []string{"queued", "drained", "cancel", "failed"} {
		t.Run(mode, func(t *testing.T) {
			s, a := enabledFixture(t)
			a.active.lib.Options.Before = 25
			a.active.lib.Options.After = 35
			var down, up, start, end time.Time
			a.ptt = func(string) (func() error, error) {
				down = time.Now()
				return func() error { up = time.Now(); return nil }, nil
			}
			queued := make(chan struct{})
			a.play = func(ctx context.Context, _ audio.Route, raw []byte) error {
				start = time.Now()
				defer func() { end = time.Now(); close(queued) }()
				if mode == "drained" {
					return waitDelay(ctx, 160)
				}
				if mode == "failed" {
					return errors.New("device")
				}
				return nil
			}
			if !a.begin("F11", wheel.Point{}) {
				t.Fatal("wheel refused")
			}
			a.finish("F11", wheel.Point{Y: -210}, true)
			select {
			case <-queued:
			case <-time.After(2 * time.Second):
				t.Fatal("no audio")
			}
			if mode == "cancel" {
				a.abort()
			}
			a.wg.Wait()
			a.poll()
			r := s.lastClip.Load()
			if down.IsZero() || up.IsZero() || r == nil || r.ClipMs != 100 || r.Route != "local" || start.Sub(down) < 25*time.Millisecond {
				t.Fatal(down, up, start, r)
			}
			switch mode {
			case "cancel":
				if r.Result != "cancelled" {
					t.Fatal(r)
				}
			case "failed":
				if r.Result != "error" {
					t.Fatal(r)
				}
			default:
				if up.Sub(start) < 135*time.Millisecond || up.Sub(end) < 35*time.Millisecond || r.HeldMs < 160 || r.Result != "complete" {
					t.Fatal("early release", r)
				}
			}
			t.Logf("backend=%s clip=%d ms PTT=%d ms status=%s", mode, r.ClipMs, r.HeldMs, r.Result)
		})
	}
}
func TestBuiltInPacksHold(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time simulated playback")
	}
	catalog, err := defaults()
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range catalog.Packs {
		for _, w := range p.Wheels {
			if w.Kind != "sound" {
				continue
			}
			hot := w.Key
			for _, key := range []string{"MOUSE4", "MOUSE5"} {
				t.Run(p.StockID+"/"+key+"-"+hot, func(t *testing.T) {
					t.Parallel()
					s := studioFixture(t)
					l, e := defaults()
					if e != nil {
						t.Fatal(e)
					}
					initial, e := compile(l)
					if e != nil {
						t.Fatal(e)
					}
					s.current.Store(initial)
					l.Active = i
					l.Options.Direct = false
					l.Options.LocalPTT = true
					s.bindings.Store(&dotakeys.Keys{TeamPTT: key})
					if e := s.store(l); e != nil {
						t.Fatal(e)
					}
					a := &app{live: live{st: s}, overlay: true, done: make(chan result, 1)}
					a.syncLibrary()
					var down, up int
					a.ptt = func(binding string) (func() error, error) {
						if binding != key {
							t.Fatal(binding)
						}
						down++
						return func() error { up++; return nil }, nil
					}
					a.play = func(ctx context.Context, r audio.Route, pcm []byte) error {
						for _, v := range pcm {
							if v != 0 {
								return nil
							}
						}
						return errors.New("all zero")
					}
					if !a.begin(hot, wheel.Point{}) {
						t.Fatal(key)
					}
					a.finish(hot, wheel.Point{Y: -210}, true)
					select {
					case result := <-a.done:
						a.done <- result
					case <-time.After(15 * time.Second):
						t.Fatal("missing playback result")
					}
					a.poll()
					a.wg.Wait()
					r := s.lastClip.Load()
					if down != 1 || up != 1 || r == nil || r.Result != "complete" || r.HeldMs < r.ClipMs+550 {
						t.Fatal(down, up, r)
					}
					t.Logf("simulated %s, embedded WAV %d ms, requested hold %d ms", key, r.ClipMs, r.HeldMs)
				})
			}
		}
	}
}
