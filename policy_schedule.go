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
	// A verified route can disappear even though the USB endpoint and
	// game process are unchanged. Never use this bit to grant audio.
	wasReady, recheck                 bool
	fastAfter                         time.Time
	bridgeAccount                     string
	preparing                         bool
	checkedBridge                     bool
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
	p.checkedBridge = false
}

// A true result reserves exactly one worker until done. A recovery only
// needs a live Dota PID. It cannot be turned into an ordinary cycle.
func (p *policySchedule) start(now time.Time, route policyRoute, phase uint32, idle bool) bool {
	return p.schedule(now, route, phase, idle, nil, nil)
}

func (p *policySchedule) schedule(now time.Time, route policyRoute, phase uint32, idle bool, lookup func() string, focused func() bool) bool {
	selected := route.run != nil && route.run.retrySelection.Swap(false)
	if route.pid == 0 {
		p.requested = false
		p.quietSince, p.emptySince = time.Time{}, time.Time{}
		p.preparing = false
		return false
	}
	if route.pid != p.route.pid {
		p.recoveries, p.nextRecovery = 0, time.Time{}
	}
	if route != p.route {
		p.route = route
		p.wasReady, p.recheck = false, false
		p.quietSince, p.emptySince = time.Time{}, time.Time{}
		p.preparing = false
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
	case discordRestartReady:
		p.wasReady = true
		p.recheck = false
		p.rearm()
	case discordJoin, discordChatFirst:
		// The helper has validated a solo or paired route since the last cycle.
		p.rearm()
	}
	// A new Watch is issued only after the helper has observed a stable
	// shared capture. Consume the accelerated slot once, then rate-limit
	// another ready/lost loop even if the helper repeatedly re-arms.
	if phase == discordRestartWatch && p.wasReady && !p.stopped {
		p.wasReady = false
		p.recheck = true
		if !now.Before(p.fastAfter) {
			p.nextCycle = now
		}
	}
	// Overlap the existing quiet period and Steam lookup with the
	// baseline. No worker, command or PTT is allowed in Ambiguous.
	prewarm := phase == discordAmbiguous && lookup != nil && route.run != nil &&
		route.run.captureStats.Load()&255 >= 2 && p.attempts < policyMaxAttempts
	if (phase == discordRestartWatch || prewarm) && lookup != nil && !p.stopped && !p.checkedBridge && !now.Before(p.nextCycle) {
		p.checkedBridge = true
		if account := lookup(); validSteamID.MatchString(account) {
			p.bridgeAccount = account
		}
	}
	if (phase == discordRestartWatch || prewarm) && idle && p.bridgeAccount != "" && (focused == nil || !focused()) {
		idle = false
	}
	if p.preparing && !prewarm && phase != discordRestartWatch {
		p.checkedBridge = false
		p.bridgeAccount = ""
	}
	p.preparing = prewarm
	if (phase != discordRestartWatch && !prewarm) || !idle || p.stopped || now.Before(p.nextCycle) {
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
	if prewarm || now.Sub(p.quietSince) < policyQuiet {
		return false
	}
	p.quietSince = time.Time{}
	p.retryAllowed, p.requested = false, false
	p.attempts++
	if p.recheck {
		p.fastAfter = now.Add(policyCooldown)
	}
	return true
}

func (p *policySchedule) done(now time.Time, r policyReport) {
	p.nextCycle = now.Add(policyCooldown)
	p.bridgeAccount = ""
	p.checkedBridge = false
	p.recheck = false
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
		p.wasReady = r.First && r.Second && r.Ready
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

// Keep live scheduling separate from the immutable previous attempt.
// Never include the account, endpoint, process ID or foreground app.
type policyWait struct {
	Method  string `json:"method"`
	Reason  string `json:"reason"`
	Seconds int    `json:"seconds,omitempty"`
	Recheck bool   `json:"recheck,omitempty"`
}

func (p *policySchedule) waiting(now time.Time, phase uint32, block string) policyWait {
	if p.pending || p.stopped || p.route.pid == 0 || phase != discordRestartWatch || p.attempts >= policyMaxAttempts && !p.requested {
		return policyWait{}
	}
	w := policyWait{Method: "auto", Reason: block, Recheck: p.recheck}
	if now.Before(p.nextCycle) {
		w.Reason = "cooldown"
		w.Seconds = int((p.nextCycle.Sub(now) + time.Second - 1) / time.Second)
		return w
	}
	if p.bridgeAccount != "" {
		w.Method = "dota"
	} else if p.checkedBridge {
		w.Method = "windows"
	}
	if w.Reason == "" {
		w.Reason = "idle"
	}
	return w
}

func (s *Studio) publishWait(w policyWait) {
	if w.Reason == "" {
		s.policyWait.Store(nil)
	} else if last := s.policyWait.Load(); last == nil || *last != w {
		s.policyWait.Store(&w)
	}
}
