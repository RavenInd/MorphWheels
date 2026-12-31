package main

import (
	"fmt"
	"time"
)

const (
	policyQuiet       = 450 * time.Millisecond
	policyCooldown    = 30 * time.Second
	policyMaxAttempts = 2
)

// Only the monitor goroutine owns this state. A missing sample, PTT, or a
// reset of the observer after a partial restart does not create a new route.
type policyRoute struct {
	pid uint32
	run *quadRun
	usb *micWindow
}

type policySchedule struct {
	bridgeAccount                     string
	route                             policyRoute
	quietSince, emptySince, nextCycle time.Time
	attempts                          int
	stopped                           bool
	retryAllowed, requested           bool

	pending      bool
	recoveries   int
	nextRecovery time.Time
}

func (p *policySchedule) rearm() {
	p.retryAllowed, p.requested = false, false
	p.stopped = false
	p.attempts = 0
	p.bridgeAccount = ""
}

// A true result reserves exactly one worker until done. A recovery only
// needs a live Dota PID. It cannot be turned into an ordinary cycle.
func (p *policySchedule) start(now time.Time, route policyRoute, phase uint32, idle bool) bool {
	selected := route.run != nil && route.run.retrySelection.Swap(false)
	if route.pid == 0 {
		p.requested = false
		p.quietSince, p.emptySince = time.Time{}, time.Time{}
		return false
	}
	if route.pid != p.route.pid {
		p.recoveries, p.nextRecovery = 0, time.Time{}
	}
	if route != p.route {
		p.route = route
		p.quietSince, p.emptySince = time.Time{}, time.Time{}
		p.rearm()
	}
	if p.pending {
		if p.recoveries >= 4 || now.Before(p.nextRecovery) {
			return false
		}
		p.recoveries++
		return true
	}

	if phase != discordWaiting {
		p.emptySince = time.Time{}
	}
	switch phase {
	case discordWaiting:
		if p.emptySince.IsZero() {
			p.emptySince = now
		} else if now.Sub(p.emptySince) >= 1800*time.Millisecond {
			p.rearm()
		}
	case discordJoin, discordChatFirst, discordRestartReady:
		// The helper has validated a solo or paired route since the last cycle.
		p.rearm()
	}
	if phase != discordRestartWatch || !idle || p.stopped || now.Before(p.nextCycle) {
		p.requested = false
		p.quietSince = time.Time{}
		return false
	}
	// Only a new selection after cooldown can request one extra check.
	// Any intervening change of phase, device, game or PTT drops it.
	if p.attempts >= policyMaxAttempts {
		if selected && p.retryAllowed && p.attempts == policyMaxAttempts {
			p.requested = true
		}
		if !p.requested {
			return false
		}
	}
	if p.quietSince.IsZero() {
		p.quietSince = now
		return false
	}
	if now.Sub(p.quietSince) < policyQuiet {
		return false
	}
	p.quietSince = time.Time{}
	p.retryAllowed, p.requested = false, false
	p.attempts++
	return true
}

func (p *policySchedule) done(now time.Time, r policyReport) {
	p.nextCycle = now.Add(policyCooldown)
	p.retryAllowed, p.requested = r.selectionRetry(), false
	p.pending = r.Step == "restore_pending"
	if p.pending {
		// Count only recovery workers, not the original assignment.
		delay := time.Second
		if p.recoveries == 1 {
			delay = 5 * time.Second
		} else if p.recoveries >= 2 {
			delay = 30 * time.Second
		}
		p.nextRecovery = now.Add(delay)
		return
	}
	p.recoveries = 0
	switch r.Step {
	case "ready":
		p.rearm()
	case "no_restart", "one_restart", "not_ready":
		p.stopped = !r.Restored
	case "observer_unavailable", "input_unverified", "game_unavailable", "cancelled":
		p.stopped = r.Writes != 0 && !r.Restored
	default:
		// Recovery, a user's choice, and unsupported configurations must
		// never cause repeated writes on an unchanged route.
		p.stopped = true
	}
}

// Only a restored mixer attempt without a single observed restart may
// hand off to Dota. This is the second slot, never an extra mixer retry.
func (p *policySchedule) handoff(now time.Time, r policyReport, account string) bool {
	if p.pending || p.stopped || p.bridgeAccount != "" || p.attempts != 1 || r.Attempt != 1 || r.Method == "dota" ||
		r.Step != "no_restart" || !r.Restored || r.Recovery || r.First || r.Second || r.Ready ||
		!validSteamID.MatchString(account) {
		return false
	}
	p.bridgeAccount = account
	p.nextCycle = now.Add(time.Second)
	return true
}

// An unavailable game or a failed capture probe made no writes. After a
// real switch require evidence of rollback. Never retry user preferences,
// failed restores or unknown worker outcomes.
func (r policyReport) selectionRetry() bool {
	if r.Recovery || r.Method == "dota" || r.Attempt != policyMaxAttempts {
		return false
	}
	switch r.Step {
	case "one_restart", "no_restart", "not_ready":
		return r.Restored
	case "observer_unavailable", "input_unverified", "game_unavailable", "cancelled":
		return r.Writes == 0 || r.Restored
	}
	return false
}

func blockedRouteStatus(phase, stats uint32, r *policyReport) string {
	step, attempt := "idle", 0
	if r != nil {
		step, attempt = r.Step, r.Attempt
	}
	return fmt.Sprintf(" · Route %d · Sessions %d · SFX %d · Reconnect %s #%d", phase, stats&255, (stats>>8)&255, step, attempt)
}
