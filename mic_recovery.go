package main

import (
	"strings"
	"time"
)

// These two states are local to the client. The helper's IPC phase and ABI
// stay unchanged: the helper can be alive while its input is unavailable.
const (
	quadMissing uint32 = quadFailed + 1
	quadWarming uint32 = quadFailed + 2

	// A3.3 on QuadCast S: first non-zero frame 4218 ms after packets began.
	// This is a settling margin, not a signal detector. Never open a second
	// capture stream or require speech. MorphSession still checks the actual
	// Dota capture owner, mute, graph and advancing APO blocks on each send.
	micSettleTime = 5 * time.Second
)

func (q *quadRun) status() uint32 {
	phase := q.phase.Load()
	if phase == quadReady || phase == quadStarting {
		if pending := q.micState.Load(); pending != 0 {
			return pending
		}
	}
	return phase
}

func (q *quadRun) micHint() string {
	switch q.status() {
	case quadMissing:
		return "Ждём микрофон"
	case quadWarming:
		return "Микрофон запускается"
	}
	return ""
}

// One writer per quadRun. A notification invalidates the previous observation,
// including a removal and re-add between two polls. Only a fresh enumeration
// of active capture devices can start or finish the settling period.
type micRecovery struct {
	run         *quadRun
	target      string
	until       time.Time
	formatReady func(string) bool
}

func (m *micRecovery) changed(id string) bool {
	if !strings.EqualFold(id, m.target) {
		return false
	}
	m.run.micState.Store(quadMissing)
	m.run.recovery.Store(nil)
	m.until = time.Time{}
	return true
}

func (m *micRecovery) observe(now time.Time, present bool) {
	if !present {
		m.changed(m.target)
		return
	}
	switch m.run.micState.Load() {
	case quadMissing:
		m.until = now.Add(micSettleTime)
		m.run.recovery.Store(&micWindow{Seen: now})
		m.run.micState.Store(quadWarming)
	case quadWarming:
		// A failed probe keeps the gate closed. Retry on the next poll
		// without charging another five seconds unless the device goes away.
		if !now.Before(m.until) && m.formatReady(m.target) {
			m.run.recovery.Store(&micWindow{Seen: m.until.Add(-micSettleTime), Ready: now})
			m.run.micState.Store(0)
		}
	}
}

// The client test observes the real decisions on this run, including the
// successful format query. No second readiness timer or device identifier.
type micWindow struct{ Seen, Ready time.Time }
