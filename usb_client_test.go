package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"example.com/gachiduo/internal/audio"
)

func TestUSBRecognition(t *testing.T) {
	for i := range usbClips {
		packet, err := usbPhrase(i)
		if err != nil {
			t.Fatal(err)
		}
		other, _ := usbPhrase((i + 1) % 3)
		b := append(make([]byte, 2*15877), packet...)
		for k := 0; k < len(b); k += 2 {
			v := int16(binary.LittleEndian.Uint16(b[k:]))
			binary.LittleEndian.PutUint16(b[k:], uint16(v/3+int16(k%113)-56))
		}
		h := matchUSB(b, packet)
		if !h.ok() || h.Head.pos != 15877 || h.Drift != 0 {
			t.Fatal("attenuated and noisy", i, h)
		}
		t.Log(i, h)
		if matchUSB(other, packet).ok() || matchUSB(make([]byte, len(packet)), packet).ok() {
			t.Fatal("stale or silent")
		}
		junk := bytes.Clone(packet)
		clear(junk[len(junk)/2 : len(junk)-2*usbStamp])
		if matchUSB(junk, packet).ok() {
			t.Fatal("missing second half of speech")
		}
		clear(junk[usbStamp*2 : len(junk)-2*usbStamp])
		if matchUSB(junk, packet).ok() {
			t.Fatal("markers with missing speech")
		}
		if matchUSB(packet[:len(packet)-usbStamp*2], packet).ok() {
			t.Fatal("missing end")
		}
	}
}

// A simulated input reads only the bytes actually published to the same
// quadBox as wheel playback. It never calls the recognizer or sets a verdict.
type usbFake struct {
	box    *quadBox
	off    int
	mute   bool
	closed atomic.Bool
}

func (f *usbFake) Close() error         { f.closed.Store(true); return nil }
func (f *usbFake) Discontinuities() int { return 0 }
func (f *usbFake) Read(b []byte) (int, error) {
	time.Sleep(time.Millisecond)
	if f.closed.Load() {
		return 0, io.EOF
	}
	clear(b)
	x := f.box
	seq := x.Seq.Load()
	if seq != x.Ack.Load() {
		if x.Probe.Load() != seq {
			return 0, errors.New("not local")
		}
		n := int(x.Size.Load())
		x.Started.Store(seq)
		x.Blocks.Add(1)
		if !f.mute {
			copy(b, x.PCM[f.off:n])
		}
		f.off += len(b)
		if f.off >= n {
			x.Ack.Store(seq)
		}
	}
	return len(b), nil
}
func TestUSBNoFalseApproval(t *testing.T) {
	q, box := testQuad()
	pkt, _ := usbPhrase(0)
	f := &usbFake{box: box, mute: true}
	p, err := measureUSB(t.Context(), q, sampleMic, pkt, nil, func(string) (usbInput, error) { return f, nil })
	if err == nil || !p.Receipt.Ack || !p.Receipt.Started || !f.closed.Load() || p.Match.ok() {
		t.Fatal(p, err)
	}
	// An ordinary send must clear the per-request diagnostic mode.
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if q.send(ctx, pkt, nil) == nil || box.Probe.Load() != 0 || box.Cancel.Load() != 2 {
		t.Fatal("sticky probe mode")
	}
}
func TestUSBClient(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, a := enabledFixture(t)
	q, box := testQuad()
	q.input.Store(&audio.Endpoint{Input: true, ID: sampleMic, Name: "Private label"})
	s.quad.Store(q)
	var streams []*usbFake
	var missing atomic.Bool
	oldOpen, oldAbsent := usbOpen, usbAbsent
	defer func() { s.stopTest(); s.testWG.Wait(); usbOpen, usbAbsent = oldOpen, oldAbsent }()
	usbOpen = func(id string) (usbInput, error) {
		if id != sampleMic {
			t.Error("wrong endpoint")
		}
		if len(streams) > 0 && !streams[len(streams)-1].closed.Load() {
			t.Error("capture overlap")
		}
		f := &usbFake{box: box}
		streams = append(streams, f)
		return f, nil
	}
	usbAbsent = func(id string) bool { return missing.Load() && id == sampleMic }
	wait := func(step string) *usbStatus {
		t.Helper()
		for until := time.Now().Add(25 * time.Second); time.Now().Before(until); time.Sleep(8 * time.Millisecond) {
			st, _ := s.usbAction("status", 0)
			if st.Step == step {
				return st
			}
			if st.Done {
				t.Fatal(st.Report)
			}
		}
		t.Fatalf("timeout waiting for %s", step)
		return nil
	}
	s.game.Store(true)
	if _, e := s.usbAction("start", 0); e == nil {
		t.Fatal("ran in game")
	}
	s.game.Store(false)
	if _, e := s.usbAction("start", 0); e != nil {
		t.Fatal(e)
	}
	if _, e := s.usbAction("start", 0); e == nil || a.inputAllowed() {
		t.Fatal("concurrent action")
	}
	unplug := wait("unplug")
	m := testMicRecovery(q)
	m.changed(sampleMic)
	time.Sleep(300 * time.Millisecond)
	if s.usb.Load().state.Load().Step != "unplug" {
		t.Fatal("accepted notification without physical absence")
	}
	missing.Store(true)
	wait("plug")
	missing.Store(false)
	now := time.Now()
	m.observe(now, true)
	wait("warming")
	m.observe(now.Add(4218*time.Millisecond), true)
	if q.active() || box.Seq.Load() != 1 {
		t.Fatal("published early")
	}
	m.observe(now.Add(5*time.Second), true)
	result := wait("done")
	s.testWG.Wait()
	if !result.Passed || result.Run != unplug.Run || box.Seq.Load() != 3 || len(streams) != 3 || !streams[2].closed.Load() || s.configuring.Load() || !a.inputAllowed() {
		t.Fatal(result.Report)
	}
	if !strings.Contains(result.Report, "после USB 2/2") || strings.Contains(result.Report, "Private label") || strings.Contains(result.Report, sampleMic) {
		t.Fatal("invalid report")
	}
	b, err := os.ReadFile(result.File)
	if err != nil || string(b) != "\ufeff"+result.Report || filepath.Dir(result.File) != filepath.Join(home, "MorphWheels") {
		t.Fatal("bad export", err)
	}
	t.Log(result.Report)
}

type blockedUSB struct{ closed chan struct{} }

func (b blockedUSB) Close() error             { close(b.closed); return nil }
func (b blockedUSB) Discontinuities() int     { return 0 }
func (b blockedUSB) Read([]byte) (int, error) { <-b.closed; return 0, io.EOF }
func TestUSBCancel(t *testing.T) {
	q, box := testQuad()
	b := blockedUSB{make(chan struct{})}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	pkt, _ := usbPhrase(0)
	if _, err := measureUSB(ctx, q, sampleMic, pkt, nil, func(string) (usbInput, error) { return b, nil }); err == nil || box.Seq.Load() != 0 {
		t.Fatal("published during blocked read")
	}
}
func TestUSBAccess(t *testing.T) {
	s := studioFixture(t)
	for _, arg := range []string{"", s.token} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "http://"+s.host+"/usb-test", strings.NewReader("{\"Action\":\"start\",\"Target\":\"wrong\"}"))
		req.Header.Set("X-GachiDuo", arg)
		s.ServeHTTP(rec, req)
		if arg == "" && rec.Code != 403 || arg != "" && rec.Code != 400 {
			t.Fatal(rec.Code)
		}
	}
}

type stereoFixture struct{ *bytes.Reader }

func (stereoFixture) Close() error         { return nil }
func (stereoFixture) Discontinuities() int { return 0 }
func TestUSBStereo(t *testing.T) {
	var src bytes.Buffer
	for _, v := range []float32{1, 1, .5, -.5, -.25, -.75, 2, 2, float32(math.NaN()), 0} {
		_ = binary.Write(&src, binary.LittleEndian, v)
	}
	in := &usbStereo{usbInput: stereoFixture{bytes.NewReader(src.Bytes())}}
	dst := make([]byte, 8)
	if n, err := in.Read(dst); err != nil || n != 8 {
		t.Fatal(n, err)
	}
	for i, want := range []int16{32767, 0, -16383, 32767} {
		if got := int16(binary.LittleEndian.Uint16(dst[i*2:])); got != want {
			t.Fatal(i, got)
		}
	}
	if _, err := in.Read(dst[:2]); err == nil {
		t.Fatal("invalid float accepted")
	}
	if !bytes.Equal(in.scratch[:], make([]byte, len(in.scratch))) {
		t.Fatal("audio retained")
	}
}

func TestUSBDiscordConflict(t *testing.T) {
	q, box := testQuad()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	acked := make(chan struct{})
	go func() {
		defer close(acked)
		for box.Seq.Load() == 0 && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
		}
		box.Result.Store(11)
		box.Ack.Store(box.Seq.Load())
	}()
	cued := false
	err := q.send(ctx, make([]byte, 9600), func() { cued = true })
	<-acked
	var route *routeFailure
	if cued || !errors.As(err, &route) || route.code != "MW11" || route.retry || box.Probe.Load() != 0 {
		t.Fatal(err)
	}
	if !strings.Contains(englishStatus("Ошибка звука · "+err.Error()), "Discord is using") {
		t.Fatal("missing conflict message")
	}
	for _, code := range []uint32{3, 4, 8} {
		if strings.Contains(quadProblem(code).Error(), "Discord") {
			t.Fatal("unverified Discord warning")
		}
	}
}
