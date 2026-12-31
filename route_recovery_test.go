package main

import (
	"testing"
	"time"
)

// Exercise the same foreground gate and choice of method as watchPolicy,
// with no game, microphone, Steam files, PTT or system preferences touched.
func TestDotaPrewarmAndRecheck(t *testing.T) {
	var p policySchedule
	now := time.Unix(500, 0)
	run := &quadRun{}
	route := policyRoute{pid: 42, run: run}
	calls := 0
	check := func(d time.Duration, phase uint32, idle, front, want bool) {
		t.Helper()
		now = now.Add(d)
		launch := p.schedule(now, route, phase, idle, func() string { calls++; return "123" }, func() bool { return front })
		if launch != want {
			t.Fatalf("at %v phase=%d, started=%t schedule=%+v", now, phase, launch, p)
		}
	}
	const watch = discordRestartWatch
	check(0, discordAmbiguous, true, true, false)
	if calls != 0 {
		t.Fatal("Steam probe before a stable pair")
	}
	check(time.Second, watch, true, false, false)
	if p.waiting(now, watch, "focus") != (policyWait{Method: "dota", Reason: "focus"}) {
		t.Fatal(p)
	}
	check(time.Second, watch, true, true, false)
	check(policyQuiet, watch, false, true, false)
	check(time.Second, watch, true, true, false)
	check(policyQuiet-time.Millisecond, watch, true, true, false)
	check(time.Millisecond, watch, true, true, true)
	if p.attempts != 1 || p.bridgeAccount != "123" || calls != 1 || p.recheck {
		t.Fatal("unexpected Windows detour", p, calls)
	}
	ready := policyReport{Method: "dota", Step: "ready", Taps: 2, First: true, Second: true, Ready: true}
	p.done(now, ready)
	check(time.Second, discordRestartReady, true, true, false)
	check(time.Second, discordBlocked, true, true, false)
	check(time.Second, watch, true, false, false)
	check(time.Second, watch, true, true, false)
	check(policyQuiet, watch, true, true, true)
	if !p.recheck || calls != 2 || p.attempts != 1 || p.bridgeAccount != "123" {
		t.Fatal(p, calls)
	}
	// Repeated losses do not send a burst of taps.
	p.done(now, ready)
	check(time.Second, watch, true, true, false)
	if w := p.waiting(now, watch, ""); w.Reason != "cooldown" || w.Seconds != 29 || !w.Recheck {
		t.Fatal(w)
	}
	check(28*time.Second, watch, true, true, false)
	check(time.Second, watch, true, true, false)
	check(policyQuiet, watch, true, true, true)
	// A partial game command can never be retried blindly.
	p.done(now, policyReport{Method: "dota", Step: "one_restart", Taps: 2, First: true})
	check(time.Minute, watch, true, true, false)
	check(time.Minute, watch, true, true, false)
	if !p.stopped || p.waiting(now, watch, "").Reason != "" {
		t.Fatal(p)
	}
}
func TestBridgeSelectionRespectsRecoveryAndOptOut(t *testing.T) {
	now := time.Unix(500, 0)
	route := policyRoute{pid: 1, run: &quadRun{}}
	for _, account := range []string{"", "0", "not an account"} {
		var p policySchedule
		for i := 0; i < 2; i++ {
			start := p.schedule(now, route, discordRestartWatch, true, func() string { return account }, func() bool { t.Fatal("game input when disabled"); return false })
			if start != (i == 1) || p.bridgeAccount != "" {
				t.Fatal(p)
			}
			now = now.Add(policyQuiet)
		}
	}
	p := policySchedule{pending: true}
	if !p.schedule(now, route, discordRestartWatch, false, func() string { t.Fatal("rollback bypass"); return "" }, nil) || !p.pending || p.attempts != 0 {
		t.Fatal(p)
	}
}
func TestDotaRecheckCannotInheritStaleState(t *testing.T) {
	now := time.Unix(500, 0)
	r := policyRoute{pid: 12, run: &quadRun{}}
	p := policySchedule{route: r}
	p.done(now, policyReport{Method: "dota", Step: "ready", First: true, Second: true, Ready: true})
	r.usb = &micWindow{Seen: now}
	if p.start(now.Add(time.Second), r, discordRestartWatch, true) || p.start(now.Add(time.Second+policyQuiet), r, discordRestartWatch, true) || p.recheck || p.wasReady {
		t.Fatal("new USB generation reused previous proof")
	}
}

func TestFirstSharedTimingIsHistoricalOnly(t *testing.T) {
	s := &Studio{gate: &matchGate{}}
	s.game.Store(true)
	q, _ := testQuad()
	s.quad.Store(q)
	q.captureStats.Store(2 | 1<<8)
	q.discordPhase.Store(discordRestartReady)
	start := time.Now()
	s.sampleSharedStart(q, start)
	if s.matchSharedMS() != nil {
		t.Fatal("lobby counted as a match")
	}
	s.gate.record(0, start.Unix(), true, start)
	s.policyBusy.Store(true)
	s.sampleSharedStart(q, start)
	if s.matchSharedMS() != nil {
		t.Fatal("worker still running")
	}
	s.policyBusy.Store(false)
	s.sampleSharedStart(q, start.Add(43*time.Millisecond))
	s.gate.record(0, start.Unix()+1, true, start.Add(time.Second))
	s.sampleSharedStart(q, start.Add(time.Second))
	q.discordPhase.Store(discordRestartWatch)
	if ms := s.matchSharedMS(); ms == nil || *ms != 43 || s.sharedRouteReady() {
		t.Fatal("lost first sample or reused proof")
	}
	s.gate.record(0, start.Unix()+2, false, start.Add(2*time.Second))
	s.gate.record(0, start.Unix()+3, true, start.Add(3*time.Second))
	if s.matchSharedMS() != nil {
		t.Fatal("previous match")
	}
}
