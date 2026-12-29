package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPWDelayedOpenAndCancel(t *testing.T) {
	ctx := context.Background()
	calls := 0
	p := func(context.Context, string) ([]string, string, error) {
		calls++
		if calls < 7 {
			return nil, "", routeFail("PW02", "waiting", true)
		}
		return []string{"ok"}, "", nil
	}
	args, err := awaitPW(ctx, "42", p, time.Second, time.Millisecond)
	if err != nil || calls != 7 || args[0] != "ok" {
		t.Fatal(calls, args, err)
	}
	calls = 0
	stop := func(context.Context, string) ([]string, string, error) {
		calls++
		return nil, "", routeFail("PW09", "ambiguous", false)
	}
	if _, err := awaitPW(ctx, "42", stop, time.Second, time.Millisecond); calls != 1 || !strings.HasPrefix(err.Error(), "PW09") {
		t.Fatal(calls, err)
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := awaitPW(c, "42", p, time.Second, time.Millisecond); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal(calls, err)
	}
	remain := func(context.Context, string) ([]string, string, error) {
		return nil, "", routeFail("PW04", "idle", true)
	}
	if _, err := awaitPW(ctx, "42", remain, 20*time.Millisecond, time.Millisecond); err == nil || !strings.HasPrefix(err.Error(), "PW04") {
		t.Fatal(err)
	}
}
func TestPWRuntimeNamesAndPortDirections(t *testing.T) {
	const g = `[
 {"id":1,"type":"PipeWire:Interface:Client","info":{"props":{"pipewire.sec.pid":42,"application.process.id":7,"application.process.binary":"/games/dota2"}}},
 {"id":2,"type":"PipeWire:Interface:Node","info":{"props":{"media.class":"Audio/Source","node.description":"Headset"}}},
 {"id":3,"type":"PipeWire:Interface:Node","info":{"state":"running","props":{"media.class":"Stream/Input/Audio","client.id":1,"object.serial":33}}},
 {"id":4,"type":"PipeWire:Interface:Port","info":{"direction":"input","props":{"node.id":"3","format.dsp":"32 bit float mono audio","object.serial":44}}},
 {"id":5,"type":"PipeWire:Interface:Link","info":{"state":"active","input-node-id":3,"input-port-id":4,"output-node-id":2,"props":{"object.serial":55}}}
]`
	for _, c := range []struct{ a, b, code string }{
		{"", "", ""}, {"/games/dota2", "", ""}, {"/games/dota2", "gamehelper", "PW15"},
		{"pid\":42", "pid\":10", "PW05"}, {"running", "idle", "PW04"}, {"active", "paused", "PW10"},
		{"Audio/Source", "Audio/Source/Virtual", "PW11"}, {"mono", "stereo", "PW07"}, {"\"input\"", "\"output\"", "PW08"},
		{"port-id\":4", "port-id\":12", "PW12"}, {"serial\":44", "serial\":0", "PW13"},
	} {
		v := strings.Replace(g, c.a, c.b, 1)
		args, _, e := pwTarget([]byte(v), "42")
		if c.code == "" {
			if e != nil || len(args) != 6 {
				t.Fatal(c, e, args)
			}
		} else if e == nil || !strings.HasPrefix(e.Error(), c.code) {
			t.Fatal(c, e)
		}
	}
	if _, _, e := pwTarget([]byte(g+"trailing"), "42"); e == nil {
		t.Fatal("invalid dump")
	}
}
func TestPWFailureCodes(t *testing.T) {
	for n := 2; n <= 11; n++ {
		if !strings.HasPrefix(helperProblem(n).Error(), "MV") {
			t.Fatal(n)
		}
	}
	s, a := enabledFixture(t)
	a.clip = clipReport{Route: "direct", Result: "playing"}
	a.releaseVoice("error", helperProblem(6))
	if r := s.lastClip.Load(); r == nil || r.Code != "MV06" || r.Result != "error" {
		t.Fatal(r)
	}
}
