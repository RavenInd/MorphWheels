package main

import "time"

// Offsets of the first observations during a playable GSI interval. A
// negative offset denotes an unseen phase (including phases before GSI).
// All state is local diagnostics, never consulted for authorizing playback.
type matchSteps struct {
	Mic    int64 `json:"mic"`
	Pair   int64 `json:"pair"`
	Watch  int64 `json:"watch"`
	Cycle  int64 `json:"cycle"`
	First  int64 `json:"first"`
	Second int64 `json:"second"`
}

type sharedTiming struct {
	start   time.Time
	steps   matchSteps
	elapsed int64
}

// Sample on the existing helper heartbeat. Never export process, client,
// device or session identities. Publish only on change.
func (s *Studio) sampleSharedStart(q *quadRun, now time.Time) {
	if s.gate == nil || q == nil || s.quad.Load() != q || !s.game.Load() {
		return
	}
	v := s.gate.latest.Load()
	if v == nil || !v.playable || v.playableSince.IsZero() || now.Before(v.playableSince) || now.Sub(v.at) >= gsiTTL {
		return
	}
	old := s.firstShared.Load()
	next := sharedTiming{start: v.playableSince, steps: matchSteps{-1, -1, -1, -1, -1, -1}, elapsed: -1}
	if old != nil && old.start == v.playableSince {
		if old.elapsed >= 0 {
			return
		}
		next = *old
	}
	ms := now.Sub(v.playableSince).Milliseconds()
	mark := func(at *int64, ok bool) {
		if ok && *at < 0 {
			*at = ms
		}
	}
	if q.active() {
		phase := q.discordPhase.Load()
		mark(&next.steps.Mic, true)
		mark(&next.steps.Pair, q.captureStats.Load()&255 >= 2 && (phase == discordAmbiguous || phase >= discordRestartWatch && phase <= discordRestartReady))
		mark(&next.steps.Watch, phase == discordRestartWatch)
		p := s.policy.Load()
		mark(&next.steps.Cycle, p != nil && p.Step == "running" && !p.Recovery)
		mark(&next.steps.First, phase == discordRestartReturn)
		mark(&next.steps.Second, phase == discordRestartVerify)
		mark(&next.elapsed, s.sharedRouteReady())
	}
	if old == nil || *old != next {
		s.firstShared.Store(&next)
	}
}

func (s *Studio) liveTiming() *sharedTiming {
	if s.gate == nil || !s.matchAllowed() {
		return nil
	}
	v, t := s.gate.latest.Load(), s.firstShared.Load()
	if v == nil || t == nil || v.playableSince != t.start {
		return nil
	}
	return t
}
func (s *Studio) matchSharedMS() *int64 {
	if t := s.liveTiming(); t != nil && t.elapsed >= 0 {
		ms := t.elapsed
		return &ms
	}
	return nil
}
func (s *Studio) matchStages() *matchSteps {
	if t := s.liveTiming(); t != nil {
		steps := t.steps
		return &steps
	}
	return nil
}

// Windows uptime marks are modulo 2^32. Report durations only. Arming is
// included in time to switch. The last stage includes return and validation.
type cycleSteps struct {
	Arm         int64 `json:"arm"`
	ToSwitch    int64 `json:"toSwitch"`
	Between     int64 `json:"between"`
	AfterReturn int64 `json:"afterReturn"`
}

func (r *policyReport) recordSteps(boot uint32, arm int64) {
	marks, count := r.Marks, r.Marked
	r.Marks, r.Marked = [2]uint32{}, 0
	if count < 1 || count > 2 || r.Recovery {
		return
	}
	first := int64(marks[0] - boot)
	if first > r.ElapsedMS+32 {
		return
	}
	m := cycleSteps{Arm: arm, ToSwitch: first, Between: -1, AfterReturn: -1}
	if count == 2 {
		delta := int64(marks[1] - marks[0])
		if first+delta <= r.ElapsedMS+32 {
			m.Between = delta
			m.AfterReturn = max(0, r.ElapsedMS-first-delta)
		}
	}
	r.Steps = &m
}
