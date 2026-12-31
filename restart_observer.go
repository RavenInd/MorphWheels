package main

import (
	"context"
	"time"
)

// Mirrors voice::EdgeResult. These words explain refusals, never authorize a clip.
var observationNames = [...]string{
	"no_event", "accepted", "publication_timeout", "event_order", "late_start", "sample_gap",
	"timeout", "peer_changed", "queue_busy", "graph_changed", "no_drop", "short_drop",
	"wrong_rate", "session_state", "timer_failed", "continuity_lost", "observer_failed", "extra_event",
}

type edgeObservation struct {
	Result string `json:"result"`
	Lag    uint32 `json:"lag"`
	Gap    uint32 `json:"gap"`
	Checks uint32 `json:"checks"`
}

func decodeEdge(word uint32) edgeObservation {
	reason := "unknown"
	if i := word & 255; i < uint32(len(observationNames)) {
		reason = observationNames[i]
	}
	return edgeObservation{reason, word >> 8 & 255, word >> 16 & 255, word >> 24}
}

// Arm before launching the policy process. No PCM lock is held while waiting.
// An interrupted USB session or a stale ack must never start a switch.
func (q *quadRun) armObserver(ctx context.Context, idle func() bool) uint32 {
	if !q.mu.TryRLock() {
		return 0
	}
	b := q.box
	if b == nil || !q.active() || b.DiscordPhase.Load() != discordRestartWatch || b.Arm.Load() != 0 {
		q.mu.RUnlock()
		return 0
	}
	ticket := q.armSeq.Add(1)
	if ticket == 0 {
		ticket = q.armSeq.Add(1)
	}
	b.Arm.Store(ticket)
	q.mu.RUnlock()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(600 * time.Millisecond)
	defer deadline.Stop()
	for idle() && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-deadline.C:
			q.finishObserver(ticket, nil)
			return 0
		case <-ticker.C:
			q.mu.RLock()
			valid := q.box == b && q.active() && b.Arm.Load() == ticket && b.DiscordPhase.Load() == discordRestartWatch
			ready := valid && b.Armed.Load() == ticket
			q.mu.RUnlock()
			if !valid {
				q.finishObserver(ticket, nil)
				return 0
			}
			if ready && ctx.Err() == nil && idle() {
				return ticket
			}
		}
	}
	q.finishObserver(ticket, nil)
	return 0
}

func (q *quadRun) finishObserver(ticket uint32, r *policyReport) {
	if ticket == 0 {
		return
	}
	q.mu.RLock()
	defer q.mu.RUnlock()
	b := q.box
	if b == nil || !b.Arm.CompareAndSwap(ticket, 0) || r == nil || b.Armed.Load() != ticket {
		return
	}
	r.Observer = make([]edgeObservation, 2)
	for i := range r.Observer {
		r.Observer[i].Result = "not_requested"
		if r.Marked > i {
			r.Observer[i] = decodeEdge(0)
		}
	}
	// Correlate observations with actual commands rather than their ordinal
	// in RestartProof. A lone return must not be labelled the first tap.
	for i := range b.Observations {
		word := b.Observations[i].Load()
		if word == 0 {
			continue
		}
		at := b.ObservedAt[i].Load()
		// Unsigned differences tolerate a wrap of the boot clock.
		for j := 1; j >= 0; j-- {
			if j >= r.Marked || at-r.Marks[j] > 1500 {
				continue
			}
			if r.Observer[j].Result == "no_event" {
				r.Observer[j] = decodeEdge(word)
			}
			break
		}
	}
}

func (c *policyCycle) markSwitch(back bool) {
	if c.stamp == nil {
		return
	}
	i := 0
	if back {
		i = 1
	}
	c.report.Marks[i] = c.stamp()
	c.report.Marked = i + 1
}
