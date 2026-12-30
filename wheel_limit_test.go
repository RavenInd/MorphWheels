package main

import (
	"fmt"
	"testing"

	"example.com/gachiduo/internal/render"
	"example.com/gachiduo/internal/wheel"
)

func profileWithWheels(count int) Profile {
	p := Profile{Name: "Тест"}
	for i := 0; i < count; i++ {
		k := fmt.Sprintf("F%d", i+1)
		p.Wheels = append(p.Wheels, Ring{Name: k, Key: k, Enabled: true, Kind: "team", Items: []Entry{{Text: "Top"}}})
	}
	return p
}

func TestWheelLimitAndLegacy(t *testing.T) {
	s := studioFixture(t)
	five, six := profileWithWheels(5), profileWithWheels(6)
	if _, err := validProfile(five); err != nil {
		t.Fatal(err)
	}
	if _, err := validProfile(six); err == nil {
		t.Fatal("oversized import accepted")
	}
	l := s.current.Load().lib
	l.Packs = []Profile{six}
	if _, err := compile(l); err == nil {
		t.Fatal("new pack above limit")
	}
	if err := s.store(l); err == nil {
		t.Fatal("sixth wheel saved")
	}
	if err := saveLibrary(s.file, l); err != nil {
		t.Fatal(err)
	}
	got, err := loadLibrary(s.file)
	if err != nil || len(got.shortcuts) != 6 || got.shortcuts["F6"].index != 5 {
		t.Fatal("legacy key lost", err)
	}
	s.current.Store(got)
	l = got.lib
	l.Packs = []Profile{profileWithWheels(7)}
	if err := s.store(l); err == nil {
		t.Fatal("legacy pack grew")
	}
	l.Packs = []Profile{six, {Name: "Другой", Wheels: six.Wheels}}
	if err := s.store(l); err == nil {
		t.Fatal("new oversized pack added")
	}
	l.Packs = []Profile{six}
	l.Options.Volume = 17
	if err := s.store(l); err != nil {
		t.Fatal("legacy settings", err)
	}
	l = s.current.Load().lib
	l.Packs = []Profile{five}
	if err := s.store(l); err != nil {
		t.Fatal("reduce to five", err)
	}
	l = s.current.Load().lib
	l.Packs = []Profile{six}
	if err := s.store(l); err == nil {
		t.Fatal("legacy allowance persisted after deletion")
	}
}

func TestFiveWheelsStayWarm(t *testing.T) {
	s := studioFixture(t)
	l := s.current.Load().lib
	l.Packs = []Profile{profileWithWheels(5)}
	current, err := compile(l)
	if err != nil {
		t.Fatal(err)
	}
	s.current.Store(current)
	a := &app{live: live{st: s}, overlay: true, done: make(chan result, 16)}
	a.syncLibrary()
	var first [5]*render.Dial
	for pass := 0; pass < 2; pass++ {
		for i, r := range l.Packs[0].Wheels {
			if !a.begin(r.Key, wheel.Point{}) {
				t.Fatal(r.Key)
			}
			if pass == 0 {
				first[i] = a.cache[i]
			} else if first[i] == nil || a.cache[i] != first[i] {
				t.Fatalf("recreated dial %d", i)
			}
			a.finish(r.Key, wheel.Point{}, true)
		}
	}
}
