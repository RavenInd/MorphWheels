package main

import (
	"context"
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

func TestCaptureRecovery(t *testing.T) {
	for _, tc := range []struct {
		seq   [][]string
		want  bool
		calls int
	}{
		{[][]string{nil, {}, {"mic"}}, true, 3},
		{[][]string{{"other"}, {"mic"}}, false, 1},
		{[][]string{{"mic", "other"}}, false, 1},
		{[][]string{nil, nil, nil, nil}, false, 4},
	} {
		i := 0
		got := awaitCapture(context.Background(), "MIC", func(context.Context) []string { i++; return tc.seq[i-1] }, 0)
		if got != tc.want || i != tc.calls {
			t.Fatal(tc, i, got)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	if awaitCapture(ctx, "mic", func(context.Context) []string { cancel(); return []string{"mic"} }, 0) {
		t.Fatal("cancel ignored")
	}
	if awaitCapture(ctx, "mic", func(context.Context) []string { t.Fatal("probing after cancel"); return nil }, 0) {
		t.Fatal("stale")
	}
}

func TestHardwareProfileRequiresFullRevision(t *testing.T) {
	if !matchingAudioProfile(`usb\vid_03f0&pid_0294&rev_4101&mi_00`) {
		t.Fatal("missing profile")
	}
	for _, id := range []string{"", `USB\VID_03F0&PID_0294`, `USB\VID_03F0&PID_0294&REV_4102&MI_00`, quadCastProfile + "0", "QuadCast S"} {
		if matchingAudioProfile(id) {
			t.Fatal("partial match", id)
		}
	}
}
