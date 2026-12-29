package main

import (
	"example.com/gachiduo/internal/wheel"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/gachiduo/internal/audio"
)

func TestConfigureCable(t *testing.T) {
	in := audio.Endpoint{ID: "render", Name: "CABLE Input (VB-Audio Virtual Cable)"}
	out := audio.Endpoint{ID: "capture", Name: "CABLE Output (VB-Audio Virtual Cable)", Input: true}
	pair := []audio.Endpoint{in, out}
	if id, found := cableEndpoints(pair); id != "render" || !found {
		t.Fatal(id)
	}
	for _, d := range [][]audio.Endpoint{{in}, {out}, {in, out, in}, {in, out, out}} {
		if id, found := cableEndpoints(d); id != "" || !found {
			t.Fatal("incomplete or ambiguous", d)
		}
	}
	if _, present := cableEndpoints([]audio.Endpoint{{Name: "CABLE-A Input (VB-Audio Cable A)", ID: "a"}}); present {
		t.Fatal("different product")
	}
	s := studioFixture(t).current.Load()
	dir := t.TempDir()
	mark := filepath.Join(dir, cablePending)
	list := func() ([]audio.Endpoint, error) { return pair, nil }
	if next, _ := applyPendingCable(dir, s, list); next != s {
		t.Fatal("missing consent")
	}
	if err := writeAtomic(mark, []byte("route-v1")); err != nil {
		t.Fatal(err)
	}
	if next, _ := applyPendingCable(dir, s, func() ([]audio.Endpoint, error) { return []audio.Endpoint{in}, nil }); next != s {
		t.Fatal("partial")
	}
	next, msg := applyPendingCable(dir, s, list)
	if next.lib.Options.Output != "render" || next.lib.Options.AutoPTT || next.lib.Options.Mic != "" || next.lib.Options.TextMode != s.lib.Options.TextMode {
		t.Fatal(msg)
	}
	if _, e := os.Stat(mark); !os.IsNotExist(e) {
		t.Fatal("pending file not consumed")
	}
	saved, e := loadLibrary(filepath.Join(dir, "library.json"))
	if e != nil || saved.lib.Options.Output != "render" {
		t.Fatal("route not persisted")
	}
	next.lib.Options.Output = "user"
	writeAtomic(mark, []byte("route-v1"))
	if got, _ := applyPendingCable(dir, next, list); got.lib.Options.Output != "user" {
		t.Fatal("overridden")
	}
}

func TestDefaultOutputWarning(t *testing.T) {
	if !isCableSink("CABLE Input (VB-Audio Virtual Cable)") {
		t.Fatal("cable missed")
	}
	for _, v := range []string{"Наушники", "Headset USB", "CABLE Input (Other)", "CABLE Output (VB-Audio Virtual Cable)"} {
		if isCableSink(v) {
			t.Fatal(v)
		}
	}
}

func TestCableWarningBlocksPTT(t *testing.T) {
	s := studioFixture(t)
	l, e := defaults()
	if e != nil {
		t.Fatal(e)
	}
	l.Options.AutoPTT = true
	l.Options.LocalPTT = false
	l.Options.Output = "cable"
	compiled, e := compile(l)
	if e != nil {
		t.Fatal(e)
	}
	s.current.Store(compiled)
	s.cableWarning.Store(true)
	a := &app{live: live{st: s}, overlay: true}
	a.syncLibrary()
	a.ptt = func(key string) (func() error, error) { t.Fatal("PTT pressed with system mix"); return nil, nil }
	a.selected = compiled.shortcuts["F11"].index
	a.perform(wheel.Sound, 1)
	if v, _ := s.voiceResult.Load().(string); !strings.Contains(v, "приостановлен") {
		t.Fatal(v)
	}
}
