package main

import (
	"example.com/gachiduo/internal/audio"
	"testing"
)

func TestAutoCapture(t *testing.T) {
	const a = "{0.0.1.00000000}.{11111111-2222-3333-4444-555555555555}"
	const b = "{0.0.1.00000000}.{22222222-2222-3333-4444-555555555555}"
	dev := []audio.Endpoint{{ID: a, Name: "USB Mic", Input: true}, {ID: b, Name: "Headset", Input: true}, {ID: "c", Name: "CABLE Output", Input: true}, {ID: "out", Name: "USB Mic"}}
	for _, c := range []struct {
		cfg, sys, id, expect string
		active               []string
	}{
		{"USB mic", b, "", a, nil}, {"#OS_Default_Device", b, "", b, nil}, {a, b, "", a, nil}, {"gone", b, "", "", nil},
		{"", "", a, a, nil}, {"", "out", "", "", nil}, {"c", b, "", "", nil}, {b, b, "", a, []string{a}},
		{a, b, b, "", []string{a}}, {a, a, "", "", []string{a, b}}, {"", b, "", "", []string{"bad"}},
	} {
		d, m, e := resolveCapture(dev, c.cfg, c.sys, c.id, c.active)
		if d.ID != c.expect || (e != nil) != (c.expect == "") || e == nil && m == "" {
			t.Fatal(c, d, m, e)
		}
	}
	dev[1].Name = "USB Mic"
	if _, e := captureChoice(dev, "USB Mic", a, ""); e == nil {
		t.Fatal("ambiguous name")
	}
	if d, e := captureChoice(dev, "USB Mic", a, b); d.ID != b || e != nil {
		t.Fatal("selection by ID", d, e)
	}
}
func TestExclusiveRoutes(t *testing.T) {
	l, e := defaults()
	if e != nil {
		t.Fatal(e)
	}
	l.Options.Direct = true
	l.Options.AutoPTT = true
	l.Options.LocalPTT = false
	if _, e = compile(l); e != nil {
		t.Fatal(e)
	}
	for _, f := range []func(*Preferences){
		func(p *Preferences) { p.Output = "test" }, func(p *Preferences) { p.Virtual = true }, func(p *Preferences) { p.LocalPTT = true },
		func(p *Preferences) { p.Mic = "test" }, func(p *Preferences) { p.Monitor = "test" }, func(p *Preferences) { p.CaptureID = "invalid" },
	} {
		v := l
		f(&v.Options)
		if _, e = compile(v); e == nil {
			t.Fatal("conflicting route accepted")
		}
	}
}
