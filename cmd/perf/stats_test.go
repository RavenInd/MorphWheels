package main

import (
	"testing"
	"time"
)

func TestAggregate(t *testing.T) {
	now := time.Now()
	a := frame{at: now, tasks: map[id]sample{{11, 2}: {engine, 500, 33, 41}, {12, 5}: {web, 600, 80, 78}}}
	b := frame{at: now.Add(time.Second), tasks: map[id]sample{{11, 2}: {engine, 10_000_500, 15, 17}, {12, 6}: {web, 40_000_000, 20, 31}}}
	c := frame{at: now.Add(2 * time.Second), tasks: map[id]sample{{11, 2}: {engine, 10_000_500, 15, 17}}}
	var s series
	s.add(a, b, 4)
	s.add(b, c, 4)
	all := s.rows[total]
	if all.cpu != .25 || s.changes != 3 || all.count != 1 || all.maxCount != 2 || all.private/2 != 32.5 || all.maxPrivate != 48 || s.rows[web].cpu != 0 || s.rows[web].count != 0 {
		t.Fatal(s)
	}
}
func TestBrowserFamily(t *testing.T) {
	ps := map[uint32]process{1: {1, 0, editor}, 2: {2, 1, web}, 3: {3, 2, web}, 4: {4, 5, web}, 5: {5, 4, web}, 6: {6, 0, engine}, 7: {7, 6, web}}
	if !belongs(ps[3], ps, nil) || belongs(ps[4], ps, nil) || belongs(ps[7], ps, nil) {
		t.Fatal("wrong browser tree")
	}
	delete(ps, 1)
	if belongs(ps[3], ps, nil) || !belongs(ps[3], ps, map[uint32]uint64{2: 111}) {
		t.Fatal("surviving process lost")
	}
}
func TestOnlyFreshSuspension(t *testing.T) {
	const prev = "1 WebView2 suspended\n"
	if suspension(prev, prev) != "нет подтверждения" || suspension(prev, prev+"2 WebView2 suspension declined\n") != "WebView2 suspension declined" || suspension(prev, "reset") != "нет данных" {
		t.Fatal("stale status")
	}
}
