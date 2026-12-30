package main

import "time"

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
	route                             policyRoute
	quietSince, emptySince, nextCycle time.Time
	attempts                          int
	stopped                           bool

	pending      bool
	recoveries   int
	nextRecovery time.Time
}

func (p *policySchedule) rearm() {
	p.stopped = false
	p.attempts = 0
}

// A true result reserves exactly one worker until done. A recovery only
// needs a live Dota PID. It cannot be turned into an ordinary cycle.
func (p *policySchedule) start(now time.Time, route policyRoute, phase uint32, idle bool) bool {
	if route.pid == 0 {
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
	case discordJoin, discordChatFirst, discordReady, discordReadyChatFirst, discordRecovered, discordRestartReady:
		// The helper has validated a solo or paired route since the last cycle.
		p.rearm()
	}
	if phase != discordRestartWatch || !idle || p.stopped || p.attempts >= policyMaxAttempts || now.Before(p.nextCycle) {
		p.quietSince = time.Time{}
		return false
	}
	if p.quietSince.IsZero() {
		p.quietSince = now
		return false
	}
	if now.Sub(p.quietSince) < policyQuiet {
		return false
	}
	p.quietSince = time.Time{}
	p.attempts++
	return true
}

func (p *policySchedule) done(now time.Time, r policyReport) {
	p.nextCycle = now.Add(policyCooldown)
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
	case "input_unverified", "game_unavailable", "cancelled":
		p.stopped = r.Writes != 0 && !r.Restored
	default:
		// Recovery, a user's choice, and unsupported configurations must
		// never cause repeated writes on an unchanged route.
		p.stopped = true
	}
}
