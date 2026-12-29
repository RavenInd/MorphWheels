package main

import (
	"context"
	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/wheel"
	"strings"
	"testing"
)

func TestGraphTarget(t *testing.T) {
	const g = `[
 {"id":1,"type":"PipeWire:Interface:Client","info":{"props":{"application.process.id":42,"application.process.binary":"dota2"}}},
 {"id":2,"type":"PipeWire:Interface:Node","info":{"props":{"media.class":"Audio/Source","node.description":"Headset"}}},
 {"id":3,"type":"PipeWire:Interface:Node","info":{"state":"running","props":{"media.class":"Stream/Input/Audio","client.id":1,"object.serial":33}}},
 {"id":4,"type":"PipeWire:Interface:Port","info":{"props":{"port.direction":"in","node.id":"3","format.dsp":"32 bit float mono audio","object.serial":44}}},
 {"id":5,"type":"PipeWire:Interface:Link","info":{"state":"active","input-node-id":3,"input-port-id":4,"output-node-id":2,"props":{"object.serial":55}}}
]`
	a, name, e := pwTarget([]byte(g), "42")
	if e != nil || name != "Headset" || strings.Join(a, ",") != "3,33,4,44,5,55" {
		t.Fatal(a, name, e)
	}
	if _, _, e = pwTarget([]byte(g), "43"); e == nil {
		t.Fatal("wrong PID")
	}
	for _, v := range [][2]string{{"running", "idle"}, {"dota2", "steam"}, {"Audio/Source", "Audio/Sink"}, {"node.description", `node.virtual":true,"node.description`}, {"active", "paused"}, {"44", "0"}, {"port-id\":4", "port-id\":8"}, {"mono", "stereo"}, {"3,\"type\"", `3,"type":"PipeWire:Interface:Node","info":{"state":"running","props":{"media.class":"Stream/Input/Audio","client.id":1}}},{"id":8,"type"`}} {
		bad := strings.Replace(g, v[0], v[1], 1)
		if _, _, e = pwTarget([]byte(bad), "42"); e == nil {
			t.Fatal(v)
		}
	}
	if hyprKey("MOUSE4") != "mouse:275" || hyprKey("MOUSE5") != "mouse:276" || hyprKey("x,exec") != "" || !targetRE.MatchString("0xff:42:[100 400]") {
		t.Fatal("key or target")
	}
}
func TestMissingTargetNoFallback(t *testing.T) {
	s := studioFixture(t)
	l, e := defaults()
	if e != nil {
		t.Fatal(e)
	}
	l.Options.AutoPTT = true
	l.Options.LocalPTT = false
	l.Options.Direct = true
	compiled, e := compile(l)
	if e != nil {
		t.Fatal(e)
	}
	s.current.Store(compiled)
	a := &app{live: live{st: s}, overlay: true}
	a.syncLibrary()
	a.ptt = func(string) (func(), error) { t.Error("ptt"); return func() {}, nil }
	a.play = func(context.Context, audio.Route, []byte) error { t.Error("local fallback"); return nil }
	a.selected = compiled.shortcuts["F11"].index
	a.perform(wheel.Sound, 1)
	a.wg.Wait()
	if v, _ := s.voiceResult.Load().(string); !strings.Contains(v, noStream.Error()) {
		t.Fatal(v)
	}
}
