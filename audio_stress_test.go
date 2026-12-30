//go:build go1.25

package main

import (
	"context"
	"errors"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/wheel"
)

// Run the real wheel, deadlines, IPC handshake and recovery state machine.
// Only the endpoint observations, helper responses and input/output devices
// are doubles. Virtual time avoids sleeps between consecutive USB events.
func TestStressMicPTT(t *testing.T) {
	rounds := 20
	if env := os.Getenv("MW_STRESS_ROUNDS"); env != "" {
		n, err := strconv.Atoi(env)
		if err != nil || n < 1 || n > 10000 {
			t.Fatal("MW_STRESS_ROUNDS must be 1..10000")
		}
		rounds = n
	}
	s, a := enabledFixture(t)
	synctest.Test(t, func(t *testing.T) {
		s.ctx = t.Context()
		a.done = make(chan result, 16)
		q, b := testQuad()
		s.quad.Store(q)
		m := testMicRecovery(q)
		o := &a.active.lib.Options
		o.Interval, o.Before, o.After, o.MuteHeadphones = 0, 0, 0, false
		// Exercise wrap-around without reserving sequence zero (idle).
		b.Seq.Store(^uint32(0) - 2)
		b.Ack.Store(b.Seq.Load())
		var down, up, attempts, round int
		var cues atomic.Int32
		a.ptt = func(key string) (func() error, error) {
			if down != up || key != "MOUSE4" {
				t.Fatalf("round %d: unexpected down %s (%d/%d)", round, key, down, up)
			}
			down++
			return func() error {
				up++
				if up != down {
					t.Fatalf("round %d: unmatched release", round)
				}
				return nil
			}, nil
		}
		a.play = func(context.Context, audio.Route, []byte) error { t.Error("unexpected fallback"); return nil }
		a.listen = func(_ context.Context, r audio.Route, pcm []byte) error {
			if r.Mic != "" || len(pcm) != 9600 {
				t.Error("unexpected monitor route or clip")
			}
			if cues.Add(1)%2 == 0 {
				return errors.New("headphones unplugged")
			}
			return nil
		}
		advance := func(d time.Duration) { time.Sleep(d); synctest.Wait() }
		selectClip := func() {
			t.Helper()
			attempts++
			if !a.begin("F11", wheel.Point{}) {
				t.Fatalf("round %d: wheel did not open", round)
			}
			a.finish("F11", wheel.Point{Y: -210}, true)
			synctest.Wait()
		}
		blocked := func() {
			t.Helper()
			start, seq, last, stamp := down, b.Seq.Load(), s.lastClip.Load(), a.lastCommit[1]
			selectClip()
			if down != start || seq != b.Seq.Load() || last != s.lastClip.Load() || stamp != a.lastCommit[1] {
				t.Fatalf("round %d: blocked attempt changed PTT, queue, report or cooldown", round)
			}
		}
		checkIdle := func(result string) {
			t.Helper()
			a.wg.Wait()
			a.poll()
			r := s.lastClip.Load()
			if down != up || a.release != nil || a.cancel != nil || a.monitor != nil || s.playing.Load() || r == nil || r.Result != result || r.ReleaseFailed {
				t.Fatalf("round %d: expected %s, PTT %d/%d, report %+v", round, result, down, up, r)
			}
		}
		start := func() {
			t.Helper()
			selectClip()
			if down != up+1 || !s.playing.Load() {
				t.Fatalf("round %d: PTT not held", round)
			}
		}
		submit := func() uint32 {
			t.Helper()
			old := b.Seq.Load()
			advance(151 * time.Millisecond)
			id := b.Seq.Load()
			if id == old || id == 0 || b.Cancel.Load() != 0 || b.Started.Load() != 0 || b.Size.Load() != 9600 {
				t.Fatalf("round %d: invalid slot %d -> %d", round, old, id)
			}
			return id
		}
		ack := func(id uint32) {
			b.Started.Store(id)
			b.Blocks.Store(10)
			b.Result.Store(0)
			b.Ack.Store(id)
		}
		var probes int
		m.formatReady = func(id string) bool {
			if id != sampleMic {
				t.Fatal("wrong mic")
			}
			probes++
			return probes%2 == 0
		}
		for round = 0; round < rounds; round++ {
			// Lose the input during pre-roll, while the slot is owned, or in
			// the post-roll after the helper has drained the clip.
			start()
			stage := round % 3
			if stage != 0 {
				id := submit()
				if stage == 2 {
					ack(id)
					advance(110 * time.Millisecond)
				}
			}
			m.changed(sampleMic)
			a.syncLibrary()
			checkIdle("cancelled")
			if stage == 1 && b.Cancel.Load() != b.Seq.Load() {
				t.Fatal("cancel not published")
			}
			blocked()
			m.observe(time.Now(), true)
			advance(micSettleTime - time.Millisecond)
			m.observe(time.Now(), false) // removal without a device notification
			m.observe(time.Now(), true)
			advance(micSettleTime - time.Millisecond)
			m.observe(time.Now(), true)
			blocked()
			advance(time.Millisecond)
			m.observe(time.Now(), true) // format still unavailable
			blocked()
			advance(500 * time.Millisecond)
			m.observe(time.Now(), true)
			a.syncLibrary()
			if !q.active() || down != up || probes != 2*(round+1) {
				t.Fatalf("round %d: recovery failed", round)
			}
			if stage == 1 {
				blocked() // the old helper response arrived later than USB readiness
				b.Result.Store(9)
				b.Ack.Store(b.Seq.Load())
			}

			start()
			id := submit()
			blocked() // duplicate hotkey must not extend cooldown or stop this clip
			b.Started.Store(id)
			advance(200 * time.Millisecond) // the consumer drains slower than clip duration
			a.poll()
			if down == up {
				t.Fatal("PTT released before drain")
			}
			ack(id)
			advance(148 * time.Millisecond)
			a.poll()
			if down == up {
				t.Fatal("PTT released before tail")
			}
			advance(10 * time.Millisecond)
			checkIdle("complete")
			r := s.lastClip.Load()
			want := "ok"
			if cues.Load()%2 == 0 {
				want = "unavailable"
			}
			if r.HeldMs < 501 || r.HeldMs > 510 || r.Monitor != want {
				t.Fatalf("round %d: %+v", round, r)
			}
		}
		if down != 2*rounds || int(cues.Load()) != rounds+rounds/3 {
			t.Fatal("missing or duplicate transmission", down, cues.Load())
		}
		t.Logf("%d recovery cycles, %d selections, %d matched PTT pairs, %d cues, %d format probes", rounds, attempts, down, cues.Load(), probes)
	})
}

// The input loop can see a completed worker after a user has cancelled
// and selected a different clip. The stale result cannot release its PTT.
func TestStressLateResults(t *testing.T) {
	s, a := enabledFixture(t)
	synctest.Test(t, func(t *testing.T) {
		s.ctx = t.Context()
		a.done = make(chan result, 16)
		q, b := testQuad()
		s.quad.Store(q)
		o := &a.active.lib.Options
		o.Interval, o.Before, o.After, o.MuteHeadphones = 0, 0, 0, true
		down, up := 0, 0
		a.ptt = func(string) (func() error, error) {
			down++
			return func() error { up++; return nil }, nil
		}
		start := func() {
			t.Helper()
			if !a.begin("F11", wheel.Point{}) {
				t.Fatal("wheel")
			}
			a.finish("F11", wheel.Point{Y: -210}, true)
			synctest.Wait()
			a.poll()
			if down != up+1 || a.release == nil {
				t.Fatal("stale result released new PTT")
			}
		}
		for i := 0; i < 100; i++ {
			start()
			time.Sleep(151 * time.Millisecond)
			synctest.Wait()
			seq := b.Seq.Load()
			if seq == b.Ack.Load() {
				t.Fatal("no pending transfer")
			}
			b.Blocks.Store(10)
			b.Started.Store(seq)
			b.Ack.Store(seq)
			a.wg.Wait()
			if len(a.done) != 1 {
				t.Fatal("missing completion")
			}
			a.abort()
			start()
			if i%10 == 0 {
				// A silent helper neither drains nor acknowledges the slot.
				time.Sleep(18*time.Second + time.Millisecond)
				synctest.Wait()
				a.syncLibrary()
				if b.Cancel.Load() != b.Seq.Load() || b.Ack.Load() == b.Seq.Load() {
					t.Fatal("watchdog failed to signal cancellation")
				}
				b.Ack.Store(b.Seq.Load())
			} else {
				// Closing the helper during pre-roll must prevent publication.
				b.Stop.Store(1)
				a.wg.Wait()
				if b.Seq.Load() != seq {
					t.Fatal("published to stopping helper")
				}
				b.Stop.Store(0)
			}
			a.poll()
			if up != down || a.release != nil || a.cancel != nil || s.playing.Load() || s.lastClip.Load().Result == "complete" {
				t.Fatalf("round %d: stale completion, stuck PTT or false success", i)
			}
		}
		if down != 200 {
			t.Fatal("unexpected PTT count", down)
		}
	})
}
