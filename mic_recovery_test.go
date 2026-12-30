package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/wheel"
)

func testMicRecovery(q *quadRun) micRecovery {
	return micRecovery{run: q, target: sampleMic, formatReady: func(id string) bool { return id == sampleMic }}
}

func TestMicRecoveryFormatDelay(t *testing.T) {
	q, _ := testQuad()
	m := testMicRecovery(q)
	probes := 0
	m.formatReady = func(id string) bool {
		if id != sampleMic {
			t.Fatalf("wrong probe endpoint %q", id)
		}
		probes++
		return probes == 3
	}
	now := time.Now()
	m.observe(now, true)
	m.changed(sampleMic)
	m.observe(now, true)
	m.observe(now.Add(4218*time.Millisecond), true)
	if probes != 0 {
		t.Fatal("probed before settling")
	}
	for _, ms := range []int{5000, 5500, 6000} {
		m.observe(now.Add(time.Duration(ms)*time.Millisecond), true)
		if q.active() != (ms == 6000) {
			t.Fatalf("wrong readiness at %d ms", ms)
		}
	}
	m.observe(now.Add(10*time.Second), true)
	if probes != 3 {
		t.Fatal("unexpected probe on stable mic", probes)
	}
}

func TestMicRecoveryTimeline(t *testing.T) {
	q, _ := testQuad()
	m := testMicRecovery(q)
	start := time.Now()
	m.observe(start, true)
	m.changed(sampleOutput)
	m.changed("other microphone")
	if !q.active() {
		t.Fatal("initially available mic or unrelated change delayed PTT")
	}
	m.changed(strings.ToLower(sampleMic))
	if q.active() || q.status() != quadMissing {
		t.Fatal("disconnect not observed")
	}
	// A3.3: APO blocks progressed while real mic samples were still zero.
	for _, ms := range []int{0, 604, 1008, 2017, 3029, 4041, 4218, 4999} {
		m.observe(start.Add(time.Duration(ms)*time.Millisecond), true)
		if q.status() != quadWarming || q.active() {
			t.Fatalf("premature readiness at %d ms", ms)
		}
	}
	m.observe(start.Add(5*time.Second), true)
	if !q.active() {
		t.Fatal("no automatic recovery")
	}
	// Simulate a dropped removal notification and a second short unplug.
	m.observe(start.Add(6*time.Second), false)
	m.observe(start.Add(7*time.Second), true)
	m.changed(sampleMic)
	m.observe(start.Add(9*time.Second), true)
	m.observe(start.Add(12*time.Second), true)
	if q.active() {
		t.Fatal("reused the first deadline")
	}
	m.observe(start.Add(14*time.Second), false)
	if q.status() != quadMissing {
		t.Fatal("timer alone marked missing mic ready")
	}
	m.observe(start.Add(15*time.Second), true)
	q.stopping.Store(true)
	q.phase.Store(quadClosing)
	m.observe(start.Add(21*time.Second), true)
	if q.active() || q.status() != quadClosing {
		t.Fatal("restored a stopped session")
	}
}

func TestMicRecoveryWheel(t *testing.T) {
	s, a := enabledFixture(t)
	q, box := testQuad()
	s.quad.Store(q)
	m := testMicRecovery(q)
	o := &a.active.lib.Options
	o.Interval, o.Before, o.After, o.MuteHeadphones = 30000, 0, 0, true
	pressed, released := 0, 0
	a.ptt = func(string) (func() error, error) {
		pressed++
		return func() error { released++; return nil }, nil
	}
	a.play = func(context.Context, audio.Route, []byte) error { t.Error("legacy route"); return nil }
	selectClip := func() {
		t.Helper()
		if !a.begin("F11", wheel.Point{}) {
			t.Fatal("no wheel")
		}
		a.finish("F11", wheel.Point{Y: -210}, true)
	}
	now := time.Now()
	m.changed(sampleMic)
	selectClip()
	m.observe(now, true)
	m.observe(now.Add(4218*time.Millisecond), true)
	selectClip()
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if err := q.send(ctx, make([]byte, 96), nil); err == nil {
		t.Fatal("bypassed readiness gate")
	}
	m.observe(now.Add(5*time.Second), true)
	a.syncLibrary()
	if pressed != 0 || box.Seq.Load() != 0 || s.lastClip.Load() != nil || !a.lastCommit[1].IsZero() {
		t.Fatal("PTT, replay, or cooldown during recovery")
	}
	selectClip()
	id := awaitSeq(t, box)
	box.Started.Store(id)
	box.Blocks.Store(10)
	box.Ack.Store(id)
	a.wg.Wait()
	a.poll()
	if id != 1 || pressed != 1 || released != 1 || s.lastClip.Load().Result != "complete" {
		t.Fatal("first deliberate clip after recovery", id, pressed, released, s.lastClip.Load())
	}
}

func TestMicUnplugCancelsPTT(t *testing.T) {
	for _, stage := range []string{"pre-roll", "sending", "tail"} {
		t.Run(stage, func(t *testing.T) {
			s, a := enabledFixture(t)
			q, box := testQuad()
			s.quad.Store(q)
			m := testMicRecovery(q)
			o := &a.active.lib.Options
			o.Before, o.After, o.MuteHeadphones = 0, 1500, true
			if stage == "pre-roll" {
				o.Before = 1500
			}
			up := 0
			a.ptt = func(string) (func() error, error) {
				return func() error { up++; return nil }, nil
			}
			if !a.begin("F11", wheel.Point{}) {
				t.Fatal("no wheel")
			}
			a.finish("F11", wheel.Point{Y: -210}, true)
			if stage != "pre-roll" {
				id := awaitSeq(t, box)
				if stage == "tail" {
					box.Started.Store(id)
					box.Blocks.Store(1)
					box.Ack.Store(id)
					time.Sleep(30 * time.Millisecond)
				}
			}
			m.changed(sampleMic)
			a.syncLibrary()
			a.wg.Wait()
			a.poll()
			if up != 1 || a.release != nil || s.playing.Load() || s.lastClip.Load().Result != "cancelled" {
				t.Fatal("PTT not released exactly once", up, s.lastClip.Load())
			}
			if stage == "pre-roll" && box.Seq.Load() != 0 || stage == "sending" && box.Cancel.Load() != 1 {
				t.Fatal("stale PCM", box.Seq.Load(), box.Cancel.Load())
			}
		})
	}
}

func TestMicRecoveryLauncherDeadline(t *testing.T) {
	s, _ := enabledFixture(t)
	q := new(quadRun)
	s.quad.Store(q)
	q.phase.Store(quadStarting)
	m := testMicRecovery(q)
	m.changed(sampleMic)
	now := time.Now()
	m.observe(now, true)
	if s.awaitMic(time.Millisecond) == nil || q.stopping.Load() {
		t.Fatal("launcher deadline killed recovery or claimed success")
	}
	m.observe(now.Add(micSettleTime), true)
	if q.active() {
		t.Fatal("no helper handshake")
	}
	q.phase.Store(quadReady)
	if err := s.awaitMic(time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

func TestMicRecoveryRespectsOptOut(t *testing.T) {
	var q quadRun
	calls := 0
	_, err := q.waitInput(t.Context(), sampleMic, func(string) (audio.Endpoint, string, error) {
		calls++
		return audio.Endpoint{}, "", errors.New("missing")
	}, time.Millisecond, func() bool { return false })
	if err == nil || calls != 5 || q.micState.Load() != quadMissing {
		t.Fatal("unauthorized retry", calls, err)
	}
}
