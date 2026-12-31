package main

import "time"

// Sampled on the existing helper heartbeat, including when the policy
// monitor is waiting on its worker. Never used for authorizing playback.
type sharedTiming struct {
	start   time.Time
	elapsed int64
}

func (s *Studio) sampleSharedStart(q *quadRun, now time.Time) {
	if s.gate == nil || q == nil || s.quad.Load() != q {
		return
	}
	v := s.gate.latest.Load()
	if v == nil || !v.playable || v.playableSince.IsZero() || now.Sub(v.at) >= gsiTTL || !s.game.Load() {
		return
	}
	old := s.firstShared.Load()
	if old != nil && old.start == v.playableSince {
		return
	}
	if !s.sharedRouteReady() || now.Before(v.playableSince) {
		return
	}
	s.firstShared.Store(&sharedTiming{start: v.playableSince, elapsed: now.Sub(v.playableSince).Milliseconds()})
}

func (s *Studio) matchSharedMS() *int64 {
	if s.gate == nil || !s.matchAllowed() {
		return nil
	}
	v, t := s.gate.latest.Load(), s.firstShared.Load()
	if v == nil || t == nil || v.playableSince != t.start {
		return nil
	}
	ms := t.elapsed
	return &ms
}
