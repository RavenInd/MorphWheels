package main

import (
	"example.com/gachiduo/internal/render"
	"example.com/gachiduo/internal/wheel"
	"testing"
	"time"
)

func TestVoiceNoticeLatchesUntilFreshPress(t *testing.T) {
	for _, random := range []bool{false, true} {
		s, a := enabledFixture(t)
		q, b := testQuad()
		s.quad.Store(q)
		a.ptt = func(string) (func() error, error) { t.Fatal("PTT on card"); return nil, nil }
		a.active.shortcuts["F11"] = mapping{index: a.active.shortcuts["F11"].index, random: random}
		q.captureStats.Store(2 | 1<<8)
		q.discordPhase.Store(discordRestartWatch)
		center, sector := wheel.Point{}, wheel.Point{Y: -210}
		if !a.begin("F11", center) || a.voiceHold != voiceChecking || a.g.Active != 0 || a.quickMode || a.draw() == nil || len(a.cache) != 0 {
			t.Fatal("missing card or selectable sectors", random)
		}
		a.move(sector)
		a.poll()
		if a.dirty || a.g.Selected != 0 {
			t.Fatal("card reacted to mouse")
		}
		q.discordPhase.Store(discordRestartReady)
		a.poll()
		if a.voiceHold != voiceReadyAgain || !a.dirty || a.draw() == nil {
			t.Fatal("no ready prompt")
		}
		a.finish("F11", sector, true)
		if a.draw() != nil || a.trigger != "" || a.voiceHold != voiceAvailable || !a.lastCommit[1].IsZero() || s.lastClip.Load() != nil || b.Seq.Load() != 0 || len(a.lastSlot) != 0 {
			t.Fatal("queued hotkey on ready")
		}
		if !a.begin("F11", center) || a.voiceHold != voiceAvailable || a.quickMode != random || (!random && a.g.Active != wheel.Sound) {
			t.Fatal("fresh press blocked")
		}
		a.abortFor("escape")
	}
}
func TestVoiceNoticeRouteLossAndText(t *testing.T) {
	s, a := enabledFixture(t)
	q, b := testQuad()
	s.quad.Store(q)
	center, sector := wheel.Point{}, wheel.Point{Y: -210}
	if !a.begin("F11", center) || a.draw() == nil {
		t.Fatal("no solo wheel")
	}
	a.move(sector)
	if a.g.Selected != 1 {
		t.Fatal("no selection")
	}
	s.policyBusy.Store(true)
	a.poll()
	if a.g.Active != 0 || a.g.Selected != 0 || a.voiceHold != voiceChecking || a.draw() == nil {
		t.Fatal("stale selection")
	}
	a.finish("F11", sector, true)
	if b.Seq.Load() != 0 || s.lastClip.Load() != nil {
		t.Fatal("stale clip")
	}
	if !a.begin("F8", center) || a.g.Active != wheel.All || a.draw() == nil || a.voiceHold != voiceAvailable {
		t.Fatal("text blocked")
	}
	a.finish("F8", center, true)
	for _, why := range []string{"escape", "focus_lost", "timeout"} {
		if !a.begin("F11", center) || a.draw() == nil {
			t.Fatal("no card")
		}
		if why == "timeout" {
			a.refreshVoiceNotice(a.quickAt.Add(wheel.Timeout))
		} else {
			a.abortFor(why)
		}
		if a.trigger != "" || a.draw() != nil || a.wheelMic != nil {
			t.Fatal(why)
		}
	}
	s.policy.Store(&policyReport{Step: "restore_pending"})
	if !a.begin("F11", center) || a.voiceHold != voiceUnavailable {
		t.Fatal("pending restore presented as loading")
	}
	a.abortFor("escape")
	s.policy.Store(nil)
	s.policyBusy.Store(false)
	q.micState.Store(quadMissing)
	if !a.begin("F11", center) || a.voiceHold != voiceReconnect {
		t.Fatal("disconnected mic")
	}
	q.micState.Store(quadWarming)
	a.poll()
	if a.voiceHold != voiceLoading {
		t.Fatal("warming")
	}
	q.micState.Store(0)
	q.discordPhase.Store(discordWaiting)
	a.poll()
	if a.voiceHold != voiceSettling {
		t.Fatal("waiting for Dota")
	}
	a.finish("F11", sector, true)
	q.discordPhase.Store(discordSolo)
	if !a.begin("F11", center) || a.g.Active != wheel.Sound {
		t.Fatal("no solo wheel after recovery")
	}
	// Simulate a release in the same message batch as a graph change.
	q.discordPhase.Store(discordAmbiguous)
	a.finish("F11", sector, true)
	if a.draw() != nil || s.lastClip.Load() != nil || b.Seq.Load() != 0 {
		t.Fatal("release on changed graph")
	}
}
func TestNoticeStrings(t *testing.T) {
	for _, en := range []bool{false, true} {
		for state := voiceLoading; state <= voiceReadyAgain; state++ {
			title, detail := state.caption(en)
			if title == "" || detail == "" {
				t.Fatal("missing copy")
			}
			if state == voiceChecking && title != map[bool]string{false: "Загрузка фраз…", true: "Loading phrases…"}[en] {
				t.Fatal(title)
			}
			f := render.VoiceNotice(nil, render.MinDiameter, title, detail, state == voiceReadyAgain)
			if f.RGBAAt(0, 0).A != 0 || f.RGBAAt(render.MinDiameter/2, render.MinDiameter/2).A == 0 {
				t.Fatal("invalid bounds")
			}
		}
	}
}
func TestPrepareSharedRouteBeforeMatch(t *testing.T) {
	for _, disrupt := range []string{"none", "focus", "ptt", "peer"} {
		var p policySchedule
		q, _ := testQuad()
		q.captureStats.Store(2 | 1<<8)
		route := policyRoute{pid: 421, run: q}
		origin := time.Unix(100, 0)
		call := func(ms int, phase uint32, free, focused bool) bool {
			return p.schedule(origin.Add(time.Duration(ms)*time.Millisecond), route, phase, free, func() string { return "123" }, func() bool { return focused })
		}
		if call(0, discordAmbiguous, true, true) || call(510, discordAmbiguous, true, true) || p.attempts != 0 {
			t.Fatal("early switch")
		}
		if disrupt != "none" {
			state := discordAmbiguous
			if disrupt == "peer" {
				state = discordBlocked
			}
			if call(600, state, disrupt != "ptt", disrupt != "focus") {
				t.Fatal("sent during", disrupt)
			}
			if call(750, discordRestartWatch, true, true) || !call(1200, discordRestartWatch, true, true) {
				t.Fatal("did not require new quiet period", disrupt)
			}
		} else if !call(750, discordRestartWatch, true, true) {
			t.Fatal("serialized quiet period")
		}
		if p.attempts != 1 || p.bridgeAccount != "123" {
			t.Fatal(p)
		}
	}
}
func TestReportMilestones(t *testing.T) {
	s := &Studio{gate: &matchGate{}}
	s.game.Store(true)
	q, _ := testQuad()
	s.quad.Store(q)
	start := time.Now()
	s.gate.record(0, start.Unix(), true, start)
	s.sampleSharedStart(q, start)
	q.captureStats.Store(2 | 1<<8)
	for idx, phase := range []uint32{discordAmbiguous, discordRestartWatch, discordRestartWatch, discordRestartReturn, discordRestartVerify, discordRestartReady} {
		if idx == 2 {
			s.policy.Store(&policyReport{Step: "running"})
		}
		q.discordPhase.Store(phase)
		s.sampleSharedStart(q, start.Add(time.Duration(idx+1)*100*time.Millisecond))
	}
	if got := s.matchStages(); got == nil || *got != (matchSteps{0, 100, 200, 300, 400, 500}) || *s.matchSharedMS() != 600 {
		t.Fatal(got)
	}
	s.gate.reset(start.Add(time.Second))
	if s.matchStages() != nil || s.matchSharedMS() != nil {
		t.Fatal("stale timing")
	}
	r := policyReport{Marks: [2]uint32{49, 1799}, Marked: 2, ElapsedMS: 4100}
	r.recordSteps(^uint32(0)-200, 35)
	if r.Marks != [2]uint32{} || r.Marked != 0 || r.Steps == nil || *r.Steps != (cycleSteps{35, 250, 1750, 2100}) {
		t.Fatal(r)
	}
}
