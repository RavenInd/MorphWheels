package main

import (
	"context"
	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/wheel"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// This test uses no recording hardware, services, game, or input injection.
func TestQuadProcess(t *testing.T) {
	peer := os.Getenv("MW_SIM_PEER")
	if peer == "" {
		t.Skip("build voice/session/tests/sim_peer.cpp and provide MW_SIM_PEER")
	}
	s, a := enabledFixture(t)
	file, err := os.CreateTemp(t.TempDir(), "section")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	sz := int(unsafe.Sizeof(quadBox{}))
	if err := file.Truncate(int64(sz)); err != nil {
		t.Fatal(err)
	}
	m, err := syscall.Mmap(int(file.Fd()), 0, sz, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Munmap(m)
	cmd := exec.CommandContext(t.Context(), peer, file.Name())
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	b := (*quadBox)(unsafe.Pointer(&m[0]))
	deadline := time.Now().Add(4 * time.Second)
	for b.State.Load() != quadReady && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if b.Magic.Load() != quadMagic || b.State.Load() != quadReady {
		t.Fatal("ABI")
	}
	q := &quadRun{box: b}
	q.phase.Store(quadReady)
	q.discordPhase.Store(discordSolo)
	q.captureStats.Store(1 | 1<<8)
	s.quad.Store(q)
	heard := make(chan int, 1)
	a.listen = func(ctx context.Context, r audio.Route, b []byte) error {
		if r.Mic != "" || r.Output != "" || b[0] != 0x40 || b[1] != 0x1f || b[len(b)-1] != 0xe0 {
			t.Error("monitor must match post-gain samples")
		}
		heard <- len(b)
		return nil
	}
	pcm := make([]byte, 192000)
	for i := 0; i < len(pcm); i += 2 {
		x := int16(10000)
		if i >= len(pcm)/2 {
			x = -10000
		}
		pcm[i] = byte(x)
		pcm[i+1] = byte(x >> 8)
	}
	r := a.active.wheels()[len(a.active.wheels())-1]
	r.Items[0].Sound = audio.Wave(pcm)
	a.active.lib.Options.Before = 250
	a.active.lib.Options.After = 300
	var start time.Time
	var released time.Duration
	a.ptt = func(key string) (func() error, error) {
		start = time.Now()
		return func() error {
			released = time.Since(start)
			if b.Ack.Load() != 1 || b.Blocks.Load() != 200 {
				t.Error("early PTT up")
			}
			return nil
		}, nil
	}
	if !a.begin("F11", wheel.Point{}) {
		t.Fatal("no sound wheel")
	}
	a.finish("F11", wheel.Point{Y: -210}, true)
	a.wg.Wait()
	a.poll()
	if err = cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	report := s.lastClip.Load()
	if len(heard) != 1 || <-heard != 192000 || report == nil || report.Monitor != "ok" || report.Result != "complete" || released < 2750*time.Millisecond || report.ClipMs != 2000 {
		t.Fatal(report, released)
	}
	t.Logf("Team PTT held %d ms for %d ms clip with delayed capture startup", report.HeldMs, report.ClipMs)
}
