package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTemporaryVoiceLifecycle(t *testing.T) {
	for _, insert := range []bool{false, true} {
		raw := "\"config\"\r\n{\r\n \"convars\"\r\n {\r\n  \"sound_device_override\" \"speakers\"\r\n"
		if !insert {
			raw += "  \"voice_device_override\" \"USB Mic\"\r\n"
		}
		raw += "  \"volume\" \"0.4\"\r\n }\r\n}\r\n"
		dir, f, file := voiceFixture(t, raw)
		p := voiceSession{dir, "123", file}
		guard := func() bool { return true }
		for n := 0; n < 2; n++ {
			v, e := findVoice(dir)
			if e != nil {
				t.Fatal(e)
			}
			r := routeDetails(v, voiceBackup{Repeat: true, After: exampleCable, Output: "input", Mic: "usb", Team: "MOUSE5"})
			if repeatApproved(file, r) != (n == 1) {
				t.Fatal("reuse only after authorization")
			}
			if e := applyVoice(v, file, r, guard); e != nil {
				t.Fatal(e)
			}
			if e := p.restore(func() bool { return false }); e == nil {
				t.Fatal("guard bypassed")
			}
			data, _ := os.ReadFile(f)
			if !strings.Contains(string(data), exampleCable) {
				t.Fatal("changed config while in use")
			}
			data = []byte(strings.ReplaceAll(string(data), "0.4", "0.7"))
			if e = os.WriteFile(f, data, 0600); e != nil {
				t.Fatal(e)
			}
			if e = p.restore(guard); e != nil {
				t.Fatal(e)
			}
			data, _ = os.ReadFile(f)
			if string(data) != strings.ReplaceAll(raw, "0.4", "0.7") {
				t.Fatal(string(data))
			}
			if !repeatApproved(file, r) {
				t.Fatal("missing approval")
			}
			r.Mic = "unrelated"
			if repeatApproved(file, r) {
				t.Fatal("different mic inherited approval")
			}
		}
		if e := forgetAuto(file); e != nil {
			t.Fatal(e)
		}
		if _, e := os.Stat(file + ".auto"); !os.IsNotExist(e) {
			t.Fatal("manual undo retained preference")
		}
	}
}
func TestManualChangeWinsAtExit(t *testing.T) {
	dir, f, file := voiceFixture(t, `"voice_device_override" "Mic A"`)
	v, _ := findVoice(dir)
	r := routeDetails(v, voiceBackup{After: exampleCable, Repeat: true})
	guard := func() bool { return true }
	if e := applyVoice(v, file, r, guard); e != nil {
		t.Fatal(e)
	}
	const manual = `"voice_device_override" "Mic B"`
	if e := os.WriteFile(f, []byte(manual), 0600); e != nil {
		t.Fatal(e)
	}
	p := voiceSession{dir, "123", file}
	if e := p.restore(guard); e != nil {
		t.Fatal(e)
	}
	data, _ := os.ReadFile(f)
	if string(data) != manual || repeatApproved(file, r) {
		t.Fatal("manual choice overwritten")
	}
	if _, e := loadVoiceBackup(file + ".superseded"); e != nil {
		t.Fatal("lost archived backup", e)
	}
}
func TestExitFlow(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := &Studio{ctx: ctx, exit: cancel}
	if result, e := s.decideExit(false, true); e != nil || result != "waiting" || !s.waiting() {
		t.Fatal(result, e)
	}
	if s.paused.Load() || !s.stopping.Load() {
		t.Fatal("do not disable manual PTT")
	}
	if !s.resumeSession() || s.leaving() {
		t.Fatal("cancel")
	}
	if result, e := s.decideExit(true, true); e != nil || result != "deferred" {
		t.Fatal(result, e)
	}
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("forced exit hung")
	}
}
func TestImmediateExit(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := &Studio{ctx: ctx, exit: cancel}
	if result, e := s.requestExit(false); e != nil || result != "closing" || s.waiting() {
		t.Fatal(result, e)
	}
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("ordinary exit hung")
	}
}
