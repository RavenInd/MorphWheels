package main

import (
	"context"
	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/dotakeys"
	"example.com/gachiduo/internal/wheel"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestGameRecommendations(t *testing.T) {
	s := studioFixture(t).current.Load()
	o := &s.lib.Options
	if p := recommend(s, dotakeys.Keys{}); p.CanPTT || !p.CanSend || p.TeamChat != "ENTER" || p.AllChat != "SHIFT+ENTER" {
		t.Fatal(p)
	}
	k := dotakeys.Keys{TeamChat: "T", AllChat: "SHIFT+T", TeamPTT: "MOUSE4", PartyPTT: "MOUSE5"}
	if p := recommend(s, k); !p.CanPTT || !p.CanSend || p.TeamPTT != "MOUSE4" || p.TeamChat != "T" || p.AllChat != "SHIFT+T" {
		t.Fatal(p)
	}
	for _, invalid := range []string{"MOUSE5", "SHIFT+MOUSE4", "", "T", "UNKNOWN"} {
		k.TeamPTT = invalid
		if p := recommend(s, k); p.CanPTT {
			t.Fatal(invalid)
		}
	}
	k.TeamPTT = "MOUSE4"
	k.PartyPTT = "MOUSE4"
	if recommend(s, k).CanPTT {
		t.Fatal("party collision")
	}
	o.VoiceKey = "B"
	o.TeamKey = "Y"
	o.AllKey = "SHIFT+Y"
	p := recommend(s, k)
	if !p.CanPTT || p.TeamPTT != "B" || p.TeamChat != "Y" || p.AllChat != "SHIFT+Y" {
		t.Fatal(p)
	}
	o.TeamKey = ""
	o.AllKey = ""
	o.DefaultTeam = true
	o.DefaultAll = true
	if v := withDefaults(k, *o); v.TeamChat != "T" || v.AllChat != "SHIFT+T" {
		t.Fatal("fallback shadowed Dota keys")
	}
}
func TestLocalPTTConsent(t *testing.T) {
	l := studioFixture(t).current.Load().lib
	l.Options.AutoPTT = true
	if _, e := compile(l); e == nil {
		t.Fatal("local PTT requires opt-in")
	}
	l.Options.LocalPTT = true
	if _, e := compile(l); e != nil {
		t.Fatal(e)
	}
	l.Options.Output = "cable"
	if _, e := compile(l); e == nil {
		t.Fatal("inconsistent audio route")
	}
}
func TestChatThenVoice(t *testing.T) {
	for _, key := range []string{"MOUSE4", "MOUSE5"} {
		t.Run(key, func(t *testing.T) {
			s := studioFixture(t)
			s.bindings.Store(&dotakeys.Keys{TeamPTT: key, PartyPTT: "G", TeamChat: "ENTER", AllChat: "SHIFT+ENTER"})
			l := s.current.Load().lib
			l.Options.TextMode = "send"
			l.Options.Interval = 1200
			l.Options.AutoPTT = true
			l.Options.Output = "cable"
			l.Packs[0].Wheels[0].Random = ""
			l.Packs[0].Wheels = append(l.Packs[0].Wheels, Ring{Name: "Voice", Kind: "sound", Key: "F11", Enabled: true, Items: []Entry{{Label: "Clip", Gain: 100, Sound: audio.Wave(make([]byte, 9600))}}})
			sess, err := compile(l)
			if err != nil {
				t.Fatal(err)
			}
			s.current.Store(sess)
			a := &app{live: live{st: s}, overlay: true, done: make(chan result, 16)}
			a.syncLibrary()
			sent, held, released := 0, false, 0
			a.deliver = func(k wheel.Key, msg, bind string) error {
				if msg != "Top" || bind != "ENTER" || k != wheel.Team {
					t.Fatal("unexpected chat")
				}
				sent++
				return nil
			}
			a.ptt = func(k string) (func() error, error) {
				if k != key {
					return nil, fmt.Errorf("key mismatch")
				}
				held = true
				return func() error { held = false; released++; return nil }, nil
			}
			played := false
			a.play = func(ctx context.Context, r audio.Route, data []byte) error {
				played = held && r.Output == "cable" && len(data) == 9600
				return nil
			}
			for _, hot := range []string{"CTRL+F6", "F11"} {
				if !a.begin(hot, wheel.Point{}) {
					t.Fatal("begin")
				}
				// Keep the previous send inside the throttle window even on slow CI.
				if hot == "F11" {
					a.lastCommit[0] = time.Now()
				}
				a.finish(hot, wheel.Point{Y: -210}, true)
			}
			a.wg.Wait()
			a.poll()
			if sent != 1 || held || !played || released != 1 {
				t.Fatalf("send=%d held=%v play=%v released=%d", sent, held, played, released)
			}
			if !strings.Contains(s.voiceResult.Load().(string), key) || !strings.Contains(s.chatResult.Load().(string), "ENTER") {
				t.Fatal("lost outcome")
			}
		})
	}
}
