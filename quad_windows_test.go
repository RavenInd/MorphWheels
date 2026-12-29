package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"example.com/gachiduo/internal/audio"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
	"unsafe"
)

// Build this Go test as MorphWheels.exe alongside the non-admin peer fixture.
func TestQuadIPC(t *testing.T) {
	if unsafe.Sizeof(quadShell{}) != 112 {
		t.Fatal("SHELLEXECUTEINFOW layout")
	}
	if os.Getenv("MW_TEST_PEER") != "yes" {
		t.Skip("requires the separate non-elevated test peer")
	}
	exe, _ := os.Executable()
	var token [16]byte
	rand.Read(token[:])
	nonce := hex.EncodeToString(token[:])
	cmd := exec.CommandContext(t.Context(), filepath.Join(filepath.Dir(exe), "peer.exe"), strconv.Itoa(os.Getpid()), nonce)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	var b *quadBox
	var unmap func()
	deadline := time.Now().Add(9 * time.Second)
	for time.Now().Before(deadline) {
		b, unmap = quadMap(nonce)
		if b != nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if b == nil {
		t.Fatal("transport mapping")
	}
	defer unmap()
	b.Pulse.Add(1)
	for b.State.Load() != quadReady && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if b.State.Load() != quadReady {
		t.Fatal(b.State.Load())
	}
	q := &quadRun{box: b}
	q.phase.Store(quadReady)
	pcm := make([]byte, 960000)
	pcm[0] = 0x21
	pcm[1] = 0x43
	pcm[len(pcm)-2] = 0x34
	pcm[len(pcm)-1] = 0x12
	ctx, stop := context.WithTimeout(t.Context(), 4*time.Second)
	defer stop()
	start := time.Now()
	if err := q.play(ctx, audio.Route{}, pcm); err != nil || time.Since(start) < 100*time.Millisecond {
		t.Fatal("ack", err)
	}
	ctx2, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if q.play(ctx2, audio.Route{}, pcm) == nil {
		t.Fatal("cancellation ignored")
	}
	for b.Ack.Load() != 2 && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	b.Stop.Store(1)
	if e := cmd.Wait(); e != nil {
		t.Fatal(e)
	}
	if b.State.Load() != quadClosed || b.Cancel.Load() != 2 || b.Ack.Load() != 2 || b.Result.Load() != 9 {
		t.Fatal("shutdown")
	}
}
