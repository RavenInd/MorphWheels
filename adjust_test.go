package main

import (
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestAdjustHTTP(t *testing.T) {
	s := studioFixture(t)
	before := s.current.Load()
	call := func(data string) int {
		r := httptest.NewRequest("POST", "http://"+s.host+"/adjust", strings.NewReader(data))
		r.Header.Set("X-GachiDuo", "secret")
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, r)
		return rec.Code
	}
	for _, d := range []string{`{"Revision":1,"Enabled":true}`, `{"Revision":0,"Volume":55}`, `{"Revision":1,"Wheel":-1,"Enabled":false}`, `{"Revision":1,"Volume":101}`, `{"Revision":1,"Volume":50,"Active":0}`, `{"Revision":1,"Packs":[]}`} {
		if call(d) != 400 || s.current.Load() != before {
			t.Fatal(d)
		}
	}
	if call(`{"Revision":1,"Wheel":0,"Enabled":false}`) != 200 || s.current.Load().wheels()[0].Enabled || !before.wheels()[0].Enabled {
		t.Fatal("wheel snapshot")
	}
	if call(`{"Revision":2,"Volume":0}`) != 200 || s.current.Load().lib.Options.Volume != 0 {
		t.Fatal("volume")
	}
	if call(`{"Revision":3,"Active":1}`) != 200 || s.current.Load().lib.Active != 1 {
		t.Fatal("profile")
	}
}
func TestConcurrentChanges(t *testing.T) {
	s := studioFixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = s.adjust(adjustment{Revision: 1, Volume: &i}) }()
	}
	wg.Wait()
	if s.current.Load().lib.Revision != 2 {
		t.Fatal("lost update")
	}
}
