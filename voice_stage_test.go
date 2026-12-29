package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStageLifecycle(t *testing.T) {
	dir, _, record := voiceFixture(t, `"voice_device_override" "Mic A"`)
	v, e := findVoice(dir)
	if e != nil {
		t.Fatal(e)
	}
	r := routeDetails(v, voiceBackup{After: exampleCable, Repeat: true, Output: "device", Mic: "usb", Team: "MOUSE4"})
	p := voiceStage{record, filepath.Join(t.TempDir(), voiceFilename("123"))}
	data, _ := json.Marshal(r)
	if err := writeAtomic(record+".auto", data); err != nil {
		t.Fatal(err)
	}
	guard := func() bool { return true }
	calls := 0
	if publishVoiceCFG(v, record, p.path, r, func() bool { calls++; return calls == 1 }) == nil {
		t.Fatal("guard changed while staging")
	}
	for _, f := range []string{record, p.path} {
		if _, e := os.Lstat(f); !os.IsNotExist(e) {
			t.Fatal("partial stage", f)
		}
	}
	issue := func() {
		t.Helper()
		if err := publishVoiceCFG(v, record, p.path, r, guard); err != nil {
			t.Fatal(err)
		}
	}
	issue()
	a, _ := os.Stat(p.path)
	issue()
	b, _ := os.Stat(p.path)
	if !os.SameFile(a, b) {
		t.Fatal("rewrote a ready file")
	}
	if p.activate(func() bool { return false }) == nil {
		t.Fatal("profile switched")
	}
	if _, e := os.Lstat(record); !os.IsNotExist(e) {
		t.Fatal("live record despite profile switch")
	}
	r.Team = "MOUSE5"
	if p.ready(r) || publishVoiceCFG(v, record, p.path, r, guard) == nil {
		t.Fatal("different PTT accepted")
	}
	r.Team = "MOUSE4"
	if e := os.Remove(record + ".auto"); e != nil {
		t.Fatal(e)
	}
	if p.ready(r) || p.activate(guard) == nil {
		t.Fatal("approval revoked")
	}
	if e := p.clear(); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Lstat(p.path); !os.IsNotExist(e) {
		t.Fatal("stage survived cancellation")
	}
	if e := writeAtomic(record+".auto", data); e != nil {
		t.Fatal(e)
	}
	issue()
	if e := writeAtomic(p.path, []byte("edited by player")); e != nil {
		t.Fatal(e)
	}
	if p.ready(r) || p.clear() == nil || p.activate(guard) == nil {
		t.Fatal("accepted edited cfg")
	}
	if b, _ := os.ReadFile(p.path); string(b) != "edited by player" {
		t.Fatal("foreign edits lost")
	}
}

func TestExclusivePublish(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.cfg")
	payload := bytes.Repeat([]byte("x"), 128*1024)
	done := make(chan error, 8)
	for n := 0; n < cap(done); n++ {
		go func() { done <- exclusiveFile(path, payload) }()
	}
	wins := 0
	for n := 0; n < cap(done); n++ {
		err := <-done
		if err == nil {
			wins++
		} else if !os.IsExist(err) {
			t.Fatal(err)
		}
		data, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(data, payload) {
			t.Fatal("partial file")
		}
	}
	if wins != 1 {
		t.Fatalf("expected 1 writer, got %d", wins)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatal("leftover scratch files")
	}
}
