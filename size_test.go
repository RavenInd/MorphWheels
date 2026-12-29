package main

import (
	"example.com/gachiduo/internal/render"
	"example.com/gachiduo/internal/wheel"
	"math"
	"strings"
	"testing"
)

func TestSizeAndFullPayload(t *testing.T) {
	st := studioFixture(t)
	a := &app{live: live{st: st}, overlay: true}
	l := st.current.Load().lib
	for _, v := range []int{-1, 12, 481, 799, 816, 9999} {
		l.Options.WheelSize = v
		if _, e := compile(l); e == nil {
			t.Fatal("invalid size accepted", v)
		}
	}
	for _, v := range []int{0, 480, 576, 800} {
		l.Options.WheelSize = v
		s, e := compile(l)
		if e != nil {
			t.Fatal(e)
		}
		st.current.Store(s)
		a.syncLibrary()
		d := v
		if v == 0 {
			d = render.DefaultDiameter
		}
		if w, h := a.size(); w != d || h != d || a.point(d/2, d/2) != (wheel.Point{}) {
			t.Fatal("size", v)
		}
		if !a.begin("CTRL+F6", wheel.Point{}) {
			t.Fatal("open")
		}
		for i := 0; i < len(s.wheels()[a.selected].Items); i++ {
			theta := float64(i) * 2 * math.Pi / float64(len(s.wheels()[a.selected].Items))
			a.move(a.point(int(float64(d)*(.5+.35*math.Sin(theta))), int(float64(d)*(.5-.35*math.Cos(theta)))))
			if a.g.Selected != i+1 {
				t.Fatal("hit test", v, i)
			}
		}
		if im := a.draw(); im == nil || im.Bounds().Dx() != d {
			t.Fatal("render", v)
		}
		a.finish("CTRL+F6", a.point(d/2, d/2), true)
	}
	idx := a.active.shortcuts["CTRL+F6"].index
	msg := strings.Repeat("Проверка без сокращений. ", 9)
	l.Packs[l.Active].Wheels[idx].Items[0].Text = msg
	l.Packs[l.Active].Wheels[idx].Items[0].Label = "Коротко"
	s, e := compile(l)
	if e != nil {
		t.Fatal(e)
	}
	st.current.Store(s)
	a.syncLibrary()
	var got string
	a.deliver = func(_ wheel.Key, text, _ string) error { got = text; return nil }
	if !a.begin("CTRL+F6", wheel.Point{}) {
		t.Fatal("begin")
	}
	if a.dial[wheel.Team].Labels[0] != msg {
		t.Fatal("label hid phrase")
	}
	a.finish("CTRL+F6", wheel.Point{Y: -272}, true)
	if got != msg {
		t.Fatal("sent a different message", got)
	}
}
