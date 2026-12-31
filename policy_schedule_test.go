package main

import (
	"testing"
	"time"
)

func TestPolicyRetryBudget(t *testing.T) {
	var p policySchedule
	key := policyRoute{pid: 1, run: &quadRun{}}
	now := time.Unix(100, 0)
	check := func(delta time.Duration, phase uint32, idle, want bool) {
		t.Helper()
		now = now.Add(delta)
		if got := p.start(now, key, phase, idle); got != want {
			t.Fatalf("start=%t, phase=%d at %v, schedule=%+v", got, phase, now, p)
		}
	}
	const watch = discordRestartWatch
	check(0, watch, true, false)
	check(400*time.Millisecond, watch, false, false) // manual PTT
	check(time.Second, watch, true, false)
	check(policyQuiet-time.Millisecond, watch, true, false)
	check(time.Millisecond, watch, true, true)
	p.done(now, policyReport{Step: "one_restart", Restored: true})
	// A partial restart resets the helper. This is still the same failure.
	check(time.Second, 0, false, false)
	check(time.Second, discordAmbiguous, false, false)
	check(27*time.Second, watch, true, false)
	check(time.Second, watch, true, false)
	check(policyQuiet, watch, true, true)
	if p.attempts != 2 {
		t.Fatal("lost attempt count")
	}
	p.done(now, policyReport{Step: "no_restart", Restored: true})
	for _, phase := range []uint32{0, discordAmbiguous, discordPaused, discordWaiting, 0, watch, watch, watch} {
		check(time.Minute, phase, true, false)
	}
	check(time.Second, discordRestartReady, false, false)
	check(time.Second, watch, true, false)
	check(policyQuiet, watch, true, true)
	if p.attempts != 1 {
		t.Fatal("fresh failure not armed")
	}
}

func TestPolicyFreshRoute(t *testing.T) {
	now := time.Unix(100, 0)
	old := policyRoute{pid: 1, run: &quadRun{}}
	for _, fresh := range []policyRoute{{pid: 2, run: old.run}, {pid: 1, run: &quadRun{}}, {pid: 1, run: old.run, usb: &micWindow{Ready: now}}} {
		p := policySchedule{route: old, attempts: 2, stopped: true, nextCycle: now.Add(policyCooldown)}
		if p.start(now, fresh, discordRestartWatch, true) || p.start(now.Add(policyQuiet), fresh, discordRestartWatch, true) {
			t.Fatal("new route bypassed minimum interval")
		}
		now = now.Add(time.Minute)
		if p.start(now, fresh, discordRestartWatch, true) || !p.start(now.Add(policyQuiet), fresh, discordRestartWatch, true) || p.attempts != 1 {
			t.Fatal("new route not rearmed", p)
		}
	}
	for _, phase := range []uint32{discordWaiting, discordJoin, discordChatFirst, discordRestartReady} {
		p := policySchedule{route: old, attempts: 2}
		p.start(now, old, phase, false)
		if phase == discordWaiting && p.attempts != 2 {
			t.Fatal("brief absence reset budget")
		}
		p.start(now.Add(1800*time.Millisecond), old, phase, false)
		if p.attempts != 0 {
			t.Fatal("did not rearm", phase)
		}
	}
}

func TestObserverUnavailableNeverLeavesAPendingWrite(t *testing.T) {
	now := time.Unix(100, 0)
	key := policyRoute{pid: 1, run: &quadRun{}}
	p := policySchedule{route: key, attempts: 1}
	p.done(now, policyReport{Step: "observer_unavailable", Attempt: 1})
	if p.stopped || p.pending || p.start(now.Add(time.Second), key, discordRestartWatch, true) {
		t.Fatal(p)
	}
	if p.start(now.Add(time.Minute), key, discordRestartWatch, true) || !p.start(now.Add(2*time.Minute), key, discordRestartWatch, true) {
		t.Fatal("next slot blocked")
	}
	p.done(now, policyReport{Method: "dota", Step: "observer_unavailable", Attempt: 2})
	if p.retryAllowed || p.pending {
		t.Fatal("blind repeat")
	}
}

func TestPolicyNoBlindRepeat(t *testing.T) {
	now := time.Unix(100, 0)
	key := policyRoute{pid: 1, run: &quadRun{}}
	for _, step := range []string{"custom_input", "different_input", "defaults_differ", "user_changed", "unsupported", "recovered", "read_failed", "write_failed", "no_restart"} {
		p := policySchedule{route: key, attempts: 1}
		p.done(now, policyReport{Step: step})
		p.start(now.Add(time.Minute), key, discordRestartWatch, true)
		if p.start(now.Add(2*time.Minute), key, discordRestartWatch, true) {
			t.Fatal(step)
		}
	}
}

func TestPolicyRecoveryPriority(t *testing.T) {
	now := time.Unix(100, 0)
	key := policyRoute{pid: 1, run: &quadRun{}}
	p := policySchedule{route: key, attempts: 1}
	fail := policyReport{Step: "restore_pending"}
	p.done(now, fail)
	if p.start(now, policyRoute{}, 0, false) {
		t.Fatal("no game")
	}
	for _, delay := range []int{1, 5, 30, 30} {
		now = now.Add(time.Duration(delay) * time.Second)
		if p.start(now.Add(-time.Millisecond), key, discordRestartWatch, true) || !p.start(now, key, 0, false) || !p.pending || p.attempts != 1 {
			t.Fatalf("unexpected rollback timing %+v", p)
		}
		p.done(now, fail)
	}
	now = now.Add(time.Hour)
	key.run = &quadRun{}
	if p.start(now, key, discordRestartWatch, true) || !p.pending {
		t.Fatal("recovery loop")
	}
	key.pid++
	if !p.start(now, key, 0, false) || !p.pending {
		t.Fatal("recovery did not resume with game")
	}
	p.done(now, policyReport{Step: "recovered", Restored: true})
	if p.pending || p.start(now.Add(time.Minute), key, discordRestartWatch, true) || p.start(now.Add(2*time.Minute), key, discordRestartWatch, true) {
		t.Fatal("recovery triggered a new assignment")
	}
}

func TestPolicySelectionAfterExhaustion(t *testing.T) {
	now := time.Unix(100, 0)
	run := &quadRun{}
	key := policyRoute{pid: 1, run: run}
	const watch = discordRestartWatch
	for _, r := range []policyReport{
		{Step: "one_restart", Restored: true}, {Step: "not_ready", Restored: true}, {Step: "no_restart", Restored: true},
		{Step: "input_unverified"}, {Step: "cancelled"}, {Step: "game_unavailable"},
	} {
		r.Attempt = 2
		p := policySchedule{route: key, attempts: 2}
		p.done(now, r)
		if !r.selectionRetry() {
			t.Fatal(r)
		}
		now = now.Add(policyCooldown)
		check := func(phase uint32, idle, pick, want bool) {
			t.Helper()
			if pick {
				run.retrySelection.Store(true)
			}
			got := p.start(now, key, phase, idle)
			if got != want {
				t.Fatalf("got %v on %+v at %v, schedule %+v", got, r, now, p)
			}
			now = now.Add(policyQuiet)
		}
		now = now.Add(-time.Millisecond)
		check(watch, true, true, false)
		check(watch, true, false, false)
		check(watch, true, false, false)
		check(watch, true, true, false)
		check(watch, false, false, false)
		check(watch, true, false, false)
		check(watch, true, false, false)
		check(watch, true, true, false)
		check(discordRestartReturn, true, false, false)
		check(watch, true, false, false)
		check(watch, true, false, false)
		check(watch, true, true, false)
		check(watch, true, false, true)
		if p.attempts != 3 {
			t.Fatal(p)
		}
		r.Attempt = 3
		p.done(now, r)
		now = now.Add(time.Minute)
		for i := 0; i < 10; i++ {
			check(watch, true, true, false)
		}
	}
}

func TestPolicySelectionCannotOverride(t *testing.T) {
	for _, r := range []policyReport{
		{Step: "one_restart"}, {Step: "no_restart"}, {Step: "not_ready"}, {Step: "cancelled", Writes: 1},
		{Step: "custom_input"}, {Step: "different_input"}, {Step: "defaults_differ"},
		{Step: "unsupported"}, {Step: "restore_pending"}, {Step: "user_changed"}, {Step: "recovered", Restored: true},
		{Step: "worker_failed"}, {Step: "write_failed"}, {Step: "not_ready", Restored: true, Recovery: true},
	} {
		r.Attempt = 2
		if r.selectionRetry() {
			t.Fatal("unsafe retry", r)
		}
	}
}
