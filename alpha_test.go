package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLegacyMigrationAndUnconfirmedInput(t *testing.T) {
	s := studioFixture(t)
	orig := s.current.Load()
	l := orig.lib
	l.Options.TextMode = "send"
	l.Options.AutoPTT = true
	l.Options.LocalPTT = true
	data, _ := json.Marshal(l)
	if e := os.WriteFile(s.file, data, 0600); e != nil {
		t.Fatal(e)
	}
	converted, err := loadLibrary(s.file)
	if err != nil {
		t.Fatal(err)
	}
	o := converted.lib.Options
	if o.TextMode != "copy" || o.AutoPTT || o.LocalPTT || converted.wheels()[0].Items[0].Text != "Top" {
		t.Fatal("migration")
	}
	for _, path := range []string{"/save-editor", "/adjust"} {
		for i := 0; i < 3; i++ {
			next := orig.lib
			switch i {
			case 0:
				next.Options.AutoPTT = true
			case 1:
				next.Options.LocalPTT = true
			case 2:
				next.Options.TextMode = "send"
			}
			b, _ := json.Marshal(next)
			if path == "/adjust" {
				b, _ = json.Marshal(map[string]any{"Revision": next.Revision, "Options": next.Options})
			}
			r := httptest.NewRequest("POST", "http://"+s.host+path, bytes.NewReader(b))
			r.Header.Set("X-GachiDuo", s.token)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != 400 || s.current.Load() != orig {
				t.Fatalf("accepted input %s %d", path, i)
			}
		}
	}
	after, err := os.ReadFile(s.file)
	if err != nil || !bytes.Equal(after, data) {
		t.Fatal("mutated original")
	}
}
func TestReportPrivacyAndCapacity(t *testing.T) {
	s := studioFixture(t)
	s.note("secret private phrase")
	s.gate = &matchGate{problem: "C:\\Users\\PrivateName\\Steam"}
	s.logbook.start = time.Now()
	for i := range 10000 {
		s.logbook.add(usage{Seconds: int64(i)})
	}
	if len(s.logbook.samples) != 121 || s.logbook.samples[0].Seconds != 9879 {
		t.Fatal("ring size")
	}
	b, e := json.Marshal(s.diagnostic())
	if e != nil {
		t.Fatal(e)
	}
	for _, secret := range []string{"Top", "Bottom", "Тест", "PrivateName", "secret", "MOUSE", "Steam", "private phrase", "CTRL", "Карта", "127.0.0.1"} {
		if bytes.Contains(b, []byte(secret)) {
			t.Fatal(secret)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if _, e := s.export(false, 98); e == nil {
		t.Fatal("wrong revision")
	}
	f, e := s.export(false, 1)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.HasPrefix(f, filepath.Join(home, "MorphWheels")+string(os.PathSeparator)) {
		t.Fatal("outside home")
	}
	payload, e := os.ReadFile(f)
	if e != nil || !bytes.Contains(payload, []byte("Top")) || bytes.Contains(payload, []byte("Options")) {
		t.Fatal("pack export")
	}
	if _, e := localExport(f, "no-*.json", s.diagnostic()); e == nil {
		t.Fatal("expected disk error")
	}
	if _, e := localExport(home, "bad-*", make(chan int)); e == nil {
		t.Fatal("expected encoding error")
	}
	if found, _ := filepath.Glob(filepath.Join(home, "bad-*")); len(found) > 0 {
		t.Fatal("left partially written report")
	}
}
func TestAlternatingGSI(t *testing.T) {
	s := studioFixture(t)
	s.game.Store(true)
	s.gate = &matchGate{token: "local"}
	e := gameEvent{}
	e.Auth.Token = "local"
	e.Provider.AppID = 570
	e.Map.State = "DOTA_GAMERULES_STATE_GAME_IN_PROGRESS"
	e.Player.Team = "dire"
	e.Hero.ID = 20
	var denied int64
	for i := range 3600 {
		e.Provider.Timestamp = time.Now().Unix()
		e.Player.Activity = "playing"
		if i%2 == 1 {
			e.Player.Activity = "menu"
			denied = e.Provider.Timestamp
		}
		b, _ := json.Marshal(e)
		w := httptest.NewRecorder()
		s.gate.receive(w, httptest.NewRequest("POST", "/gsi", bytes.NewReader(b)))
		if w.Code != 200 || s.matchAllowed() != (i%2 == 0 && e.Provider.Timestamp > denied) {
			t.Fatal(i)
		}
	}
}
