package main

import (
	"context"
	"strings"
	"testing"
	"time"
	"unsafe"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/wheel"
)

func testQuad() (*quadRun, *quadBox) {
	b := new(quadBox)
	b.Magic.Store(quadMagic)
	b.State.Store(quadReady)
	q := &quadRun{box: b}
	q.phase.Store(quadReady)
	q.discordPhase.Store(discordSolo)
	q.captureStats.Store(1 | 1<<8)
	return q, b
}
func awaitSeq(t *testing.T, b *quadBox) uint32 {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for b.Seq.Load() == 0 && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	if b.Seq.Load() == 0 {
		t.Fatal("no request")
	}
	return b.Seq.Load()
}
func TestQuadWheel(t *testing.T) {
	for _, mode := range []string{"drain", "esc", "other", "nosamples", "no-start", "stale-start", "stop", "disconnect"} {
		t.Run(mode, func(t *testing.T) {
			s, a := enabledFixture(t)
			q, b := testQuad()
			s.quad.Store(q)
			o := &a.active.lib.Options
			o.AutoPTT, o.LocalPTT = true, false
			o.Before, o.After = 0, 0
			o.Output = "other output"
			r := a.active.wheels()[len(a.active.wheels())-1]
			r.Items[0].Sound[44] = 100
			a.play = func(context.Context, audio.Route, []byte) error { t.Error("local fallback"); return nil }
			var down, up time.Time
			releases := 0
			a.ptt = func(k string) (func() error, error) {
				if k != "MOUSE4" || !down.IsZero() {
					t.Fatal(k)
				}
				down = time.Now()
				return func() error { up = time.Now(); releases++; return nil }, nil
			}
			if !a.begin("F11", wheel.Point{}) {
				t.Fatal("no wheel")
			}
			a.finish("F11", wheel.Point{Y: -210}, true)
			seq := awaitSeq(t, b)
			if b.Size.Load() != 9600 || b.PCM[0] != 80 || !up.IsZero() || time.Since(down) < 149*time.Millisecond {
				t.Fatal(b.Size.Load(), b.PCM[0], up)
			}
			var drained time.Time
			switch mode {
			case "esc":
				a.abort()
			case "stop":
				q.stopping.Store(true)
				s.stopAll()
				a.syncLibrary()
			case "disconnect":
				b.State.Store(quadFailed)
			case "other":
				b.Result.Store(4)
				b.Ack.Store(seq)
			case "nosamples":
				b.Started.Store(seq)
				b.Ack.Store(seq)
			case "no-start", "stale-start":
				if mode == "stale-start" {
					b.Started.Store(seq + 1)
				}
				b.Blocks.Store(20)
				b.Ack.Store(seq)
			default:
				time.Sleep(210 * time.Millisecond)
				a.poll()
				if releases != 0 {
					t.Fatal("PTT released before acknowledgement")
				}
				a.perform(wheel.Sound, 1)
				if releases != 0 {
					t.Fatal("second clip interrupted the first")
				}
				drained = time.Now()
				b.Started.Store(seq)
				b.Blocks.Store(20)
				b.Ack.Store(seq)
			}
			a.wg.Wait()
			a.poll()
			report := s.lastClip.Load()
			if !o.AutoPTT || o.LocalPTT || o.Output != "other output" || report == nil || report.Route != "microphone" || report.ClipMs != 100 || releases != 1 || up.IsZero() || a.release != nil {
				t.Fatal(report, up, down)
			}
			switch mode {
			case "esc", "stop":
				if report.Result != "cancelled" || b.Cancel.Load() != seq {
					t.Fatal(report, b.Cancel.Load())
				}
			case "drain":
				if report.Result != "complete" || up.Sub(drained) < 149*time.Millisecond || report.HeldMs < 500 {
					t.Fatal(report)
				}
				t.Logf("PTT held for %d ms, including %d ms after acknowledgement", report.HeldMs, up.Sub(drained).Milliseconds())
			default:
				if report.Result != "error" {
					t.Fatal(report)
				}
			}
		})
	}
}
func TestQuadFrame(t *testing.T) {
	q, b := testQuad()
	if unsafe.Sizeof(*b) != 960084 || unsafe.Offsetof(b.CaptureStats) != 56 || unsafe.Offsetof(b.PCM) != 60 || unsafe.Offsetof(b.Discord) != 48 || unsafe.Offsetof(b.DiscordPhase) != 52 {
		t.Fatal("ABI")
	}
	for _, n := range []int{0, 1, 960001, 960002} {
		if q.play(t.Context(), audio.Route{}, make([]byte, n)) == nil {
			t.Fatal(n)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() { result <- q.play(ctx, audio.Route{}, make([]byte, 960000)) }()
	seq := awaitSeq(t, b)
	if b.Size.Load() != 960000 {
		t.Fatal("10 s")
	}
	cancel()
	if <-result == nil || b.Cancel.Load() != seq {
		t.Fatal("missing cancel")
	}
	if q.play(t.Context(), audio.Route{}, make([]byte, 256)) == nil {
		t.Fatal("unacknowledged overwrite")
	}
}
func TestQuadGuard(t *testing.T) {
	s, a := enabledFixture(t)
	q, _ := testQuad()
	s.quad.Store(q)
	a.ptt = func(string) (func() error, error) { t.Fatal("unexpected PTT"); return nil, nil }
	for _, k := range []string{"", "MOUSE5", "ENTER", "F11", "CTRL+V"} {
		a.bindings.TeamPTT = k
		a.perform(wheel.Sound, 1)
	}
	q.phase.Store(quadStarting)
	a.bindings.TeamPTT = "MOUSE4"
	a.perform(wheel.Sound, 1)
	if s.lastClip.Load() != nil {
		t.Fatal("unexpected clip")
	}
}

func TestDiscordMicAutomatic(t *testing.T) {
	q, b := testQuad()
	var studio Studio
	studio.quad.Store(q)
	for _, phase := range []uint32{1, 9, 10, 4, 11, 3, 5, 6} {
		b.DiscordPhase.Store(phase)
		q.syncDiscord(b)
		if b.Discord.Load() != 1 || studio.discordStatus() != phase {
			t.Fatalf("automatic route missing at phase %d", phase)
		}
	}
	q.micState.Store(quadWarming)
	q.syncDiscord(b)
	if b.Discord.Load() != 0 || studio.discordStatus() != 0 {
		t.Fatal("USB recovery retained grant")
	}
	q.micState.Store(0)
	q.syncDiscord(b)
	q.stopping.Store(true)
	q.syncDiscord(b)
	if b.Discord.Load() != 0 || studio.discordStatus() != 0 {
		t.Fatal("stopping retained grant")
	}
	for _, code := range []uint32{11, 12, 13, 14, 15} {
		msg := "Ошибка звука · " + quadProblem(code).Error()
		if catalog()[msg] == "" {
			t.Fatalf("missing English: %s", msg)
		}
	}
}

func TestDiscordGuardBeforePTT(t *testing.T) {
	s, a := enabledFixture(t)
	q, b := testQuad()
	s.quad.Store(q)
	a.ptt = func(string) (func() error, error) { t.Fatal("unverified PTT"); return nil, nil }
	a.play = func(context.Context, audio.Route, []byte) error { t.Fatal("unexpected playback"); return nil }
	b.CaptureStats.Store(2 | 1<<8)
	denied := []uint32{discordAmbiguous, discordPair, discordRecheck, discordPaused, discordRestartWatch, discordRestartReturn, discordRestartVerify, discordReady, discordReadyChatFirst, discordRecovered, discordWaiting, discordJoin, discordChatFirst, discordBlocked}
	for _, phase := range denied {
		if phase == discordBlocked {
			b.CaptureStats.Store(0) // lost observer
		}
		b.DiscordPhase.Store(phase)
		q.syncDiscord(b)
		q.syncDiscord(b)
		if !a.begin("F11", wheel.Point{}) {
			t.Fatal("no wheel")
		}
		a.finish("F11", wheel.Point{Y: -210}, true)
		if s.lastClip.Load() != nil || b.Seq.Load() != 0 || !a.lastCommit[1].IsZero() {
			t.Fatal("selection was committed", phase)
		}
	}
	b.DiscordPhase.Store(discordRecovered)
	q.syncDiscord(b)
	q.syncDiscord(b)
	if q.discordHold() == nil || b.Seq.Load() != 0 || s.playing.Load() {
		t.Fatal("delayed replay")
	}
	b.DiscordPhase.Store(discordRestartReady)
	b.CaptureStats.Store(2 | 1<<8)
	q.syncDiscord(b)
	q.syncDiscord(b)
	if q.discordHold() != nil || b.Seq.Load() != 0 || s.playing.Load() {
		t.Fatal("restart replay")
	}
	counters := s.routeCounters()
	if counters["ambiguous"] != 1 || counters["skippedBeforePTT"] != uint32(len(denied)) || counters["recovered"] != 1 {
		t.Fatal(counters)
	}
}

func TestSharedCaptureRoute(t *testing.T) {
	q, b := testQuad()
	var s Studio
	s.quad.Store(q)
	b.CaptureStats.Store(3 | 2<<8)
	for _, phase := range []uint32{discordBlocked, discordRate, discordAmbiguous, discordRestartVerify} {
		b.DiscordPhase.Store(phase)
		q.syncDiscord(b)
		if q.discordHold() == nil {
			t.Fatalf("unproven route at %d", phase)
		}
	}
	b.DiscordPhase.Store(discordRestartReady)
	for _, stats := range []uint32{0, 1 | 1<<8, 2, 2 | 3<<8 | 1<<16, 3 | 2<<8, 2 | 1<<8 | 1<<16} {
		b.CaptureStats.Store(stats)
		q.syncDiscord(b)
		if q.discordHold() == nil {
			t.Fatal("inconsistent proof", stats)
		}
	}
	b.CaptureStats.Store(3 | 2<<8 | 1<<16)
	q.syncDiscord(b)
	counts := s.routeCounters()
	if counts["sessions"] != 3 || counts["effects"] != 2 || counts["targeted"] != 1 || q.discordHold() != nil {
		t.Fatal(counts)
	}
	q.micState.Store(quadMissing)
	q.syncDiscord(b)
	if s.routeCounters()["targeted"] != 0 {
		t.Fatal("stale target after USB removal")
	}
}

// USB readiness can return before the helper has retired a cancelled slot.
// No such attempt should open the real mic, replace the report or cost a retry.
func TestQuadRejectsBeforePTT(t *testing.T) {
	for _, tc := range []string{"late-ack", "busy", "stopping", "closed", "unmapped", "wrong-magic"} {
		t.Run(tc, func(t *testing.T) {
			s, a := enabledFixture(t)
			q, b := testQuad()
			s.quad.Store(q)
			b.Seq.Store(7)
			b.Ack.Store(7)
			switch tc {
			case "late-ack":
				b.Cancel.Store(7)
				b.Ack.Store(6)
			case "busy":
				q.mu.Lock()
				defer q.mu.Unlock()
			case "stopping":
				b.Stop.Store(1)
			case "closed":
				b.State.Store(quadClosed)
			case "unmapped":
				q.box = nil
			case "wrong-magic":
				b.Magic.Store(0)
			}
			presses := 0
			a.ptt = func(string) (func() error, error) { presses++; return func() error { return nil }, nil }
			if !a.begin("F11", wheel.Point{}) {
				t.Fatal("wheel")
			}
			a.finish("F11", wheel.Point{Y: -210}, true)
			a.abort()
			a.wg.Wait()
			if presses != 0 || !a.lastCommit[1].IsZero() || s.lastClip.Load() != nil || b.Seq.Load() != 7 {
				t.Fatalf("PTT down=%d, cooldown charged=%t, seq=%d", presses, !a.lastCommit[1].IsZero(), b.Seq.Load())
			}
		})
	}
}

func TestMW12SelectionRequestsCheckOnly(t *testing.T) {
	s, a := enabledFixture(t)
	q, b := testQuad()
	s.quad.Store(q)
	s.policy.Store(&policyReport{Step: "one_restart", Attempt: 2, Restored: true, Writes: 1})
	a.ptt = func(string) (func() error, error) { t.Fatal("PTT"); return nil, nil }
	a.play = func(context.Context, audio.Route, []byte) error { t.Fatal("play"); return nil }
	b.CaptureStats.Store(2 | 1<<8)
	for _, phase := range []uint32{discordAmbiguous, discordRestartReturn, discordRestartWatch} {
		b.DiscordPhase.Store(phase)
		q.syncDiscord(b)
		s.voiceResult.Store("last clip")
		if !a.begin("F11", wheel.Point{}) || a.voiceHold != voiceChecking {
			t.Fatal("loading hint")
		}
		a.finish("F11", wheel.Point{Y: -210}, true)
		if s.voiceResult.Load() != "last clip" || q.retrySelection.Swap(false) != (phase == discordRestartWatch) || s.lastClip.Load() != nil || b.Seq.Load() != 0 {
			t.Fatal("loading overwrote diagnostics or played audio")
		}
		// A route change just before commit must still report a real MW12.
		a.perform(wheel.Sound, 1)
		if q.retrySelection.Swap(false) != (phase == discordRestartWatch) || s.lastClip.Load() != nil || !a.lastCommit[1].IsZero() || b.Seq.Load() != 0 || s.playing.Load() {
			t.Fatal("selection at", phase)
		}
		got, _ := s.voiceResult.Load().(string)
		if !strings.Contains(got, "MW12") || !strings.HasSuffix(got, " · Sessions 2 · SFX 1 · Reconnect one_restart #2") {
			t.Fatal(got)
		}
		msg := strings.SplitN(got, "  ·  ", 2)[1]
		if text := englishStatus(msg); !strings.Contains(text, "Audio error · MW12") || !strings.HasSuffix(text, "one_restart #2") {
			t.Fatal(text)
		}
	}
}
