package main

import (
	"example.com/gachiduo/internal/board"
	"example.com/gachiduo/internal/render"
	"example.com/gachiduo/internal/wheel"
	"fmt"
	"strings"
	"testing"
)

func testApp(t testing.TB) *app {
	t.Helper()
	a := &app{done: make(chan result, 4)}
	for _, role := range []string{"black", "white"} {
		p, e := board.Load(role, "examples/"+role+".md", "examples/team.md", "packs/"+role+"/audio")
		if e != nil {
			t.Fatal(e)
		}
		a.packs = append(a.packs, p)
	}
	a.init()
	return a
}
func TestTrainerAndOverlay(t *testing.T) {
	a := testApp(t)
	center := wheel.Point{}
	north := wheel.Point{Y: -214}
	for _, overlay := range []bool{false, true} {
		a.overlay = overlay
		for _, k := range []wheel.Key{wheel.All, wheel.Team, wheel.Sound} {
			a.down(k, center)
			a.move(north)
			if a.g.Selected != 1 || a.cancel != nil {
				t.Fatal(k)
			}
			m := a.draw()
			w, h := a.size()
			if m.Bounds().Dx() != w || m.Bounds().Dy() != h {
				t.Fatal("screen size")
			}
			a.abort()
			a.up(k, north, true)
			if a.cancel != nil || a.g.Active != 0 || !strings.Contains(a.status, "Отменено") {
				t.Fatal("cancel")
			}
			if overlay && a.draw() != nil {
				t.Fatal("still visible")
			}
		}
		a.down(wheel.All, center)
		a.up(wheel.All, north, true)
		if !strings.Contains(a.status, "обзор") {
			t.Fatal(a.status)
		}
		a.swap()
	}
}
func TestAllRenderedCounts(t *testing.T) {
	for count := 1; count <= 10; count++ {
		var labels []string
		for i := 1; i <= count; i++ {
			labels = append(labels, fmt.Sprint("Сектор ", i))
		}
		d := render.New(wheel.Team, labels)
		for i := 0; i <= count; i++ {
			m := d.Frame(i, true)
			if m.RGBAAt(0, 0).A != 0 || m.RGBAAt(320, 320).A != 255 {
				t.Fatal(count, i)
			}
		}
	}
}
func BenchmarkRedraw(b *testing.B) {
	a := testApp(b)
	a.overlay = true
	a.down(wheel.Team, wheel.Point{})
	n := 0
	for b.Loop() {
		n = n%10 + 1
		a.g.Selected = n
		render.BGRA(a.draw())
	}
}

func TestQuickPick(t *testing.T) {
	for n := 1; n <= 10; n++ {
		prev := 0
		for i := 0; i < 1000; i++ {
			v := randomSlot(n, prev)
			if v < 1 || v > n || n > 1 && v == prev {
				t.Fatal(n, prev, v)
			}
			prev = v
		}
	}
	a := testApp(t)
	k := wheel.Team
	a.quick(k, true)
	a.quick(k, true)
	if a.history[0][k] != 0 {
		t.Fatal("committed early")
	}
	a.abort()
	a.quick(k, false)
	if a.history[0][k] != 0 {
		t.Fatal("escape")
	}
	a.quick(k, true)
	a.quick(k, false)
	p := a.history[0][k]
	a.quick(k, false)
	if p == 0 || a.history[0][k] != p {
		t.Fatal("duplicate")
	}
	a.quick(k, true)
	a.quick(k, false)
	if a.history[0][k] == p {
		t.Fatal("repeat")
	}
	a.overlay = true
	a.quick(wheel.Sound, true)
	if a.pending != 0 {
		t.Fatal("overlay")
	}
}

func TestPhraseDelivery(t *testing.T) {
	a := testApp(t)
	var keys []wheel.Key
	a.onPhrase = func(k wheel.Key, s string) error {
		if s != a.pack().Labels(k)[0] {
			t.Fatal("wrong phrase")
		}
		keys = append(keys, k)
		return nil
	}
	mid, up := wheel.Point{}, wheel.Point{Y: -210}
	a.down(wheel.Team, mid)
	a.up(wheel.Team, up, true)
	if len(keys) != 0 {
		t.Fatal("practice must stay local")
	}
	a.overlay = true
	for _, k := range []wheel.Key{wheel.Team, wheel.All} {
		before := len(keys)
		a.down(k, mid)
		a.move(up)
		a.up(k, mid, true)
		a.down(k, mid)
		a.move(up)
		a.up(k, up, false)
		a.down(k, mid)
		a.move(up)
		a.abort()
		a.up(k, up, true)
		a.down(k, mid)
		a.move(up)
		if len(keys) != before {
			t.Fatal("unexpected commit")
		}
		a.up(k, up, true)
		a.up(k, up, true)
		if len(keys) != before+1 || keys[before] != k {
			t.Fatal("channel or repeat")
		}
	}
}
