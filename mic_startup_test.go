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

// Simulate an upgrade with a real library.json roundtrip. Only the Windows
// registry, player, headphone sink, and key injection are simulated.
func upgradedMic(t *testing.T) (*Studio, *app) {
	t.Helper()
	s, a := enabledFixture(t)
	lib := s.current.Load().lib
	o := &lib.Options
	o.Output, o.Mic, o.Monitor = sampleOutput, sampleMic, "old-monitor"
	o.Headphones = "{0.0.0.00000000}.{12345678-df23-4c66-9327-0889dc73c359}"
	o.LocalPTT = false
	o.Before, o.After = 150, 150
	rings := lib.Packs[lib.Active].Wheels
	rings[len(rings)-1].Items[0].Sound = audio.Wave(make([]byte, 2788*96))
	if err := saveLibrary(s.file, lib); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadLibrary(s.file)
	if err != nil {
		t.Fatal(err)
	}
	s.current.Store(reloaded)
	s.gate = &matchGate{}
	prev, reg := startQuad, configuredMic
	t.Cleanup(func() { startQuad, configuredMic = prev, reg })
	configuredMic = func() string { return "Microphone (3- HyperX QuadCast S)" }
	return s, a
}

func TestBoundMicUpgrade(t *testing.T) {
	s, a := upgradedMic(t)
	var starts, monitors atomic.Int32
	_, box := testQuad()
	done := make(chan struct{})
	ready := make(chan struct{})
	startQuad = func(_ *Studio, q *quadRun, action string) error {
		if action != "start" {
			t.Error(action)
		}
		starts.Add(1)
		q.box = box
		q.phase.Store(quadReady)
		q.discordPhase.Store(discordSolo)
		q.captureStats.Store(1 | 1<<8)
		close(ready)
		<-done
		return nil
	}
	defer func() {
		close(done)
		until := time.Now().Add(time.Second)
		for s.quad.Load() != nil && time.Now().Before(until) {
			time.Sleep(time.Millisecond)
		}
	}()
	s.autoMic()
	if s.quad.Load() == nil {
		t.Fatal("installed HyperX skipped because library contains a legacy output")
	}
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("startup timeout")
	}
	s.autoMic()
	s.game.Store(true)
	s.gate.latest.Store(&matchSample{at: time.Now(), playable: true})
	a.syncLibrary()
	before := a.active.lib.Options
	a.play = func(context.Context, audio.Route, []byte) error {
		t.Error("reused legacy WASAPI route")
		return errors.New("E_NOTFOUND")
	}
	a.listen = func(_ context.Context, r audio.Route, pcm []byte) error {
		monitors.Add(1)
		if r.Mic != "" || r.Output != before.Headphones || len(pcm) != 2788*96 {
			t.Error(r, len(pcm))
		}
		return nil
	}
	down, up := 0, 0
	a.ptt = func(key string) (func() error, error) {
		if key != "MOUSE4" {
			t.Fatal(key)
		}
		down++
		return func() error { up++; return nil }, nil
	}
	if !a.begin("F11", wheel.Point{}) {
		t.Fatal("wheel unavailable")
	}
	a.finish("F11", wheel.Point{Y: -210}, true)
	id := awaitSeq(t, box)
	if box.Size.Load() != 2788*96 {
		t.Fatal(box.Size.Load())
	}
	// Even if the player acknowledges immediately the key cannot be released early.
	box.Started.Store(id)
	box.Blocks.Store(279)
	box.Ack.Store(id)
	a.wg.Wait()
	a.poll()
	r := s.lastClip.Load()
	if r == nil || r.Route != "microphone" || r.ClipMs != 2788 || r.Result != "complete" || r.HeldMs < 3088 || r.Monitor != "ok" || starts.Load() != 1 || down != 1 || up != 1 || monitors.Load() != 1 {
		t.Fatalf("%+v starts=%d down=%d up=%d monitors=%d", r, starts.Load(), down, up, monitors.Load())
	}
	if a.active.lib.Options != before {
		t.Fatal("changed user preferences")
	}
	t.Logf("MOUSE4 held %d ms for %d ms clip, one microphone, one headphone copy", r.HeldMs, r.ClipMs)
}

func TestBoundMicFailureNoLegacyPTT(t *testing.T) {
	s, a := upgradedMic(t)
	startQuad = func(*Studio, *quadRun, string) error { return errors.New("HyperX unavailable") }
	s.autoMic()
	if e := s.waitForMic(); e == nil || e.Error() != "HyperX unavailable" {
		t.Fatal(e)
	}
	if s.quadMessage.Load() != "HyperX unavailable" {
		t.Fatal("no connection attempt or error")
	}
	s.game.Store(true)
	s.gate.latest.Store(&matchSample{at: time.Now(), playable: true})
	a.syncLibrary()
	a.ptt = func(string) (func() error, error) {
		t.Fatal("opened PTT without a working microphone")
		return nil, nil
	}
	a.play = func(_ context.Context, r audio.Route, _ []byte) error {
		if r.Output != a.active.lib.Options.Headphones || r.Mic != "" {
			t.Error("old voice path after startup failure", r)
		}
		return nil
	}
	if !a.begin("F11", wheel.Point{}) {
		t.Fatal("wheel unavailable")
	}
	a.finish("F11", wheel.Point{Y: -210}, true)
	a.wg.Wait()
	a.poll()
	if r := s.lastClip.Load(); r == nil || r.Route != "local" || r.HeldMs != 0 {
		t.Fatal(r)
	}
}

func TestRegisteredMicHonorsOptOut(t *testing.T) {
	s, _ := upgradedMic(t)
	base := s.current.Load().lib.Options
	if !wantsMic(base) {
		t.Fatal("registration should override stale audio outputs")
	}
	for _, f := range []func(*Preferences){
		func(o *Preferences) { o.ManualSession = true },
		func(o *Preferences) { o.AutoPTT = false },
		func(o *Preferences) { o.Direct = true },
		func(o *Preferences) { o.Virtual = true },
	} {
		o := base
		f(&o)
		if wantsMic(o) {
			t.Fatal("overrode explicit mode")
		}
	}
	configuredMic = func() string { return "" }
	if wantsMic(base) {
		t.Fatal("took over saved route without a registration")
	}
}

func TestMicUSBStartup(t *testing.T) {
	var q quadRun
	calls := 0
	lookup := func(id string) (audio.Endpoint, string, error) {
		calls++
		if id != sampleMic {
			t.Fatal("changed requested input")
		}
		switch calls {
		case 1:
			return audio.Endpoint{}, "", errors.New("still loading")
		case 2:
			return audio.Endpoint{ID: "another microphone", Input: true}, "", nil
		case 3:
			return audio.Endpoint{ID: id, Input: false}, "", nil
		}
		return audio.Endpoint{ID: id, Input: true}, "", nil
	}
	d, e := q.waitInput(t.Context(), sampleMic, lookup, time.Millisecond, nil)
	if e != nil || !d.Input || d.ID != sampleMic || calls != 4 || q.micState.Load() != quadMissing {
		t.Fatal(d, e, calls)
	}
	q.stopping.Store(true)
	if _, e := q.waitInput(t.Context(), sampleMic, lookup, time.Millisecond, nil); !errors.Is(e, context.Canceled) || calls != 4 {
		t.Fatal("retried after shutdown")
	}
}

func TestMicCheckExplicitOnly(t *testing.T) {
	s, _ := upgradedMic(t)
	prev := checkEffect
	defer func() { checkEffect = prev }()
	calls := 0
	checkEffect = func(ctx context.Context) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("no timeout")
		}
		calls++
		return nil
	}
	startQuad = func(*Studio, *quadRun, string) error { t.Error("unexpected player launch"); return nil }
	s.game.Store(true)
	if s.setQuad("check") == nil || calls != 0 {
		t.Fatal("check while in game")
	}
	s.game.Store(false)
	s.webOnly = true
	if s.setQuad("check") == nil || calls != 0 {
		t.Fatal("web-only microphone check")
	}
	s.webOnly = false
	s.configuring.Store(true)
	if s.setQuad("check") == nil || calls != 0 {
		t.Fatal("check during configuration")
	}
	s.configuring.Store(false)
	q, _ := testQuad()
	s.quad.Store(q)
	if err := s.setQuad("check"); err != nil || calls != 1 || s.quad.Load() != q || !q.active() || s.configuring.Load() {
		t.Fatal(err, calls)
	}
}
