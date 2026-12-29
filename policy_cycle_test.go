package main

import (
	"errors"
	"example.com/gachiduo/internal/wheel"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const testCapture = "{0.0.1.00000000}.{11111111-2222-3333-4444-555555555555}"
const testInterface = capturePrefix + testCapture + captureSuffix

type mockAppPolicy struct {
	current                                             [2]string
	writes                                              []string
	together, failRead, failRestore, failSecond, ignore bool
}

func (m *mockAppPolicy) read(role int) (string, uint32) {
	if m.failRead {
		return "", 0x80070005
	}
	return m.current[role], 0
}
func (m *mockAppPolicy) set(role int, v string) uint32 {
	m.writes = append(m.writes, v)
	if m.failRestore && v == "" || m.failSecond && role == 1 && v != "" {
		return 0x80070005
	}
	if !m.ignore {
		m.current[role] = v
		if m.together {
			m.current[1-role] = v
		}
	}
	return 0
}
func newTestCycle(t *testing.T, m *mockAppPolicy) policyCycle {
	return policyCycle{api: m, record: filepath.Join(t.TempDir(), "pending"), allow: func() bool { return true }, hold: func(d time.Duration) {
		if d != 5*time.Second || m.current != [2]string{testInterface, testInterface} {
			t.Fatal("incorrect assignment", m)
		}
	}}
}
func TestPolicyCycle(t *testing.T) {
	for _, together := range []bool{true, false} {
		m := &mockAppPolicy{together: together}
		p := newTestCycle(t, m)
		p.apply(testCapture)
		n := 2
		if together {
			n = 1
		}
		if p.report.Writes != n || !p.report.Restored || p.report.Step != "applied" || m.current != [2]string{} || len(m.writes) != 2*n {
			t.Fatal(p.report, m)
		}
		if _, e := os.Stat(p.record); !os.IsNotExist(e) {
			t.Fatal("pending")
		}
	}
}
func TestPolicyGuard(t *testing.T) {
	for _, m := range []*mockAppPolicy{{current: [2]string{"", "custom"}}, {current: [2]string{testInterface, ""}}, {failRead: true}} {
		p := newTestCycle(t, m)
		p.apply(testCapture)
		if len(m.writes) != 0 {
			t.Fatal("overwrote custom preference", p.report)
		}
	}
	for _, m := range []*mockAppPolicy{{failSecond: true}, {ignore: true}} {
		p := newTestCycle(t, m)
		p.apply(testCapture)
		if p.report.Step == "applied" || !p.report.Restored || m.current != [2]string{} {
			t.Fatal(p.report)
		}
	}
	m := &mockAppPolicy{}
	p := newTestCycle(t, m)
	p.apply("other")
	if len(m.writes) > 0 {
		t.Fatal("invalid endpoint")
	}
	p.allow = func() bool { return len(m.writes) == 0 }
	p.apply(testCapture)
	if p.report.Step != "cancelled" || !p.report.Restored || m.current != [2]string{} {
		t.Fatal(p.report)
	}
}
func TestPolicyBareID(t *testing.T) {
	m := &mockAppPolicy{current: [2]string{testCapture, testInterface}}
	p := newTestCycle(t, m)
	if err := os.WriteFile(p.record, policyRecord(testCapture), 0600); err != nil {
		t.Fatal(err)
	}
	p.recover()
	if !p.report.Restored || m.current != [2]string{} {
		t.Fatal("incomplete recovery")
	}
}

func TestPolicyRecovery(t *testing.T) {
	m := &mockAppPolicy{failRestore: true}
	p := newTestCycle(t, m)
	p.apply(testCapture)
	if p.report.Step != "restore_pending" || p.report.Restored {
		t.Fatal("lost undo", p.report)
	}
	q := policyCycle{record: p.record, api: m}
	m.failRestore = false
	m.current[1] = "user selection"
	q.recover()
	if q.report.Step != "user_changed" || m.current != [2]string{"", "user selection"} {
		t.Fatal("overwrote edit", m)
	}
	before := len(m.writes)
	if err := os.WriteFile(p.record, []byte("unknown"), 0600); err != nil {
		t.Fatal(err)
	}
	q.recover()
	if q.report.Step != "restore_pending" || len(m.writes) != before {
		t.Fatal("unknown journal used")
	}
}
func TestPolicySavedInput(t *testing.T) {
	for _, c := range []struct{ value, want string }{{"#OS_Default_Device", "default"}, {"", "default"}, {testCapture, "explicit"}, {"Microphone (USB)", "explicit"}, {"Other mic", "different"}} {
		if got := savedDotaInput(voiceConfig{previous: c.value}, nil, testCapture, "Microphone (USB)"); got != c.want {
			t.Fatal(c, got)
		}
	}
	if savedDotaInput(voiceConfig{}, errors.New("no file"), "", "") != "unknown" {
		t.Fatal("guessed default")
	}
}
func TestPolicyNoPTT(t *testing.T) {
	s, a := enabledFixture(t)
	q, b := testQuad()
	s.quad.Store(q)
	s.policyBusy.Store(true)
	a.ptt = func(string) (func() error, error) { t.Fatal("PTT during cycle"); return nil, nil }
	if !a.begin("F11", wheel.Point{}) {
		t.Fatal("wheel")
	}
	a.finish("F11", wheel.Point{Y: -210}, true)
	if b.Seq.Load() != 0 || !a.lastCommit[1].IsZero() || s.lastClip.Load() != nil {
		t.Fatal("queued selection")
	}
	q.resetWatch.Store(true)
	b.DiscordPhase.Store(discordRestartReturn)
	q.syncDiscord(b)
	if b.Discord.Load() != 0 || q.discordHold() == nil {
		t.Fatal("first edge survived")
	}
	b.DiscordPhase.Store(0)
	q.syncDiscord(b)
	q.syncDiscord(b)
	if b.Discord.Load() != 1 || q.resetWatch.Load() {
		t.Fatal("observer not restarted")
	}
}
func TestPolicyReports(t *testing.T) {
	for _, a := range []struct {
		phase uint32
		step  string
	}{{15, "no_restart"}, {16, "one_restart"}, {17, "not_ready"}, {18, "ready"}, {5, "no_restart"}} {
		r := policyReport{Step: "applied", Restored: true}
		r.observe(a.phase)
		r.finish()
		if r.Step != a.step {
			t.Fatal(a, r)
		}
	}
}
