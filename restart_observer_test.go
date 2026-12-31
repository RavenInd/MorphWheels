package main

import (
	"context"
	"testing"
	"time"
)

func TestObserverArmAndReceipt(t *testing.T) {
	b := new(quadBox)
	b.DiscordPhase.Store(discordRestartWatch)
	b.Armed.Store(41)
	q := &quadRun{box: b}
	q.armSeq.Store(41)
	q.phase.Store(quadReady)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	polls := 0
	ticket := q.armObserver(ctx, func() bool {
		polls++
		if polls == 2 {
			b.Armed.Store(b.Arm.Load())
		}
		return true
	})
	if polls < 2 || ticket != 42 || b.Arm.Load() != ticket {
		t.Fatalf("stale ack: %v, polls %v", ticket, polls)
	}
	report := policyReport{Marks: [2]uint32{100, 5100}, Marked: 2}
	b.ObservedAt[0].Store(5140)
	b.Observations[0].Store(1 | 9<<8 | 2<<16 | 4<<24)
	q.finishObserver(ticket-1, &report)
	if report.Observer != nil || b.Arm.Load() != ticket {
		t.Fatal("other attempt consumed")
	}
	q.finishObserver(ticket, &report)
	if b.Arm.Load() != 0 || len(report.Observer) != 2 || report.Observer[0].Result != "no_event" ||
		report.Observer[1] != (edgeObservation{"accepted", 9, 2, 4}) || report.Ready || report.First || report.Second {
		t.Fatalf("single return must never prove both stops: %+v", report)
	}
}

func TestObserverCancelAndInvalidation(t *testing.T) {
	for _, change := range []string{"stop", "usb", "unmap", "cancel", "phase", "idle"} {
		t.Run(change, func(t *testing.T) {
			b := new(quadBox)
			q := &quadRun{box: b}
			q.phase.Store(quadReady)
			b.DiscordPhase.Store(discordRestartWatch)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ticket := q.armObserver(ctx, func() bool {
				b.Armed.Store(b.Arm.Load())
				switch change {
				case "stop":
					q.stopping.Store(true)
				case "usb":
					q.micState.Store(quadWarming)
				case "unmap":
					q.mu.Lock()
					q.box = nil
					q.mu.Unlock()
				case "cancel":
					cancel()
				case "phase":
					b.DiscordPhase.Store(discordBlocked)
				case "idle":
					return false
				}
				return true
			})
			if ticket != 0 || change != "unmap" && b.Arm.Load() != 0 {
				t.Fatal("armed after invalidation")
			}
		})
	}
}

func TestObserverBootWrap(t *testing.T) {
	b := new(quadBox)
	q := &quadRun{box: b}
	b.Arm.Store(12)
	b.Armed.Store(12)
	b.ObservedAt[0].Store(0xfffffe00)
	b.ObservedAt[1].Store(6)
	b.Observations[0].Store(1)
	b.Observations[1].Store(5 | 10<<16)
	r := policyReport{Marks: [2]uint32{0xfffffff0, 0}, Marked: 1}
	q.finishObserver(12, &r)
	if r.Observer[0].Result != "sample_gap" || r.Observer[1].Result != "not_requested" ||
		decodeEdge(255).Result != "unknown" {
		t.Fatal(r)
	}
}
