package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"

	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
	"unsafe"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/bundle"
	"example.com/gachiduo/internal/micguard"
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
	exited := make(chan struct{})
	var peerErr error
	go func() {
		peerErr = cmd.Wait()
		close(exited)
	}()
	defer func() {
		_ = cmd.Process.Kill()
		<-exited
	}()
	var b *quadBox
	var unmap func()
	deadline := time.Now().Add(9 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			t.Fatalf("peer exited before transport mapping: %v", peerErr)
		default:
		}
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
	select {
	case <-exited:
		if peerErr != nil {
			t.Fatal(peerErr)
		}
	case <-ctx.Done():
		t.Fatalf("peer shutdown: %v", ctx.Err())
	}
	if b.State.Load() != quadClosed || b.Cancel.Load() != 2 || b.Ack.Load() != 2 || b.Result.Load() != 9 {
		t.Fatal("shutdown")
	}
}

// Does not start the file, invoke UAC or use any real audio device.
func TestMicLaunchGuard(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Модуль")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "MorphSession.exe")
	if err := os.WriteFile(path, []byte("test only"), 0600); err != nil {
		t.Fatal(err)
	}
	digest, err := bundle.Hash(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{"", hex.EncodeToString(make([]byte, 32))} {
		if g, err := micguard.Lock(path, wrong); err == nil {
			g.Close()
			t.Fatal("unexpected approval")
		}
	}
	f, e := os.OpenFile(path, os.O_WRONLY, 0)
	if e != nil {
		t.Fatal(e)
	}
	pin := hex.EncodeToString(digest[:])
	g, e := micguard.Lock(path, pin)
	f.Close()
	if e == nil {
		g.Close()
		t.Fatal("concurrent writer accepted")
	}
	g, e = micguard.Lock(path, pin)
	if e != nil {
		t.Fatal(e)
	}
	func() {
		defer g.Close()
		if f, e := os.Open(path); e != nil {
			t.Error("read denied", e)
		} else {
			f.Close()
		}
		if f, e := os.OpenFile(path, os.O_WRONLY, 0); e == nil {
			f.Close()
			t.Error("write permitted")
		}
		if os.Rename(path, path+".old") == nil {
			t.Error("rename permitted")
		}
		if os.Rename(dir, dir+".old") == nil {
			t.Error("directory rename permitted")
		}
	}()
	if e = os.Rename(path, path+".old"); e != nil {
		t.Fatal("file handle leaked", e)
	}
	if e = os.Rename(dir, dir+".old"); e != nil {
		t.Fatal("directory handle leaked", e)
	}
}
