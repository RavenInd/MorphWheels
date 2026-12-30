package main

import (
	"example.com/gachiduo/internal/wheel"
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
