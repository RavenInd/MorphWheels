package main

import (
	"context"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/hyprland"
	"example.com/gachiduo/internal/wheel"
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
	a.ptt = func(string) (func() error, error) { t.Error("ptt"); return func() error { return nil }, nil }
	a.play = func(context.Context, audio.Route, []byte) error { t.Error("local fallback"); return nil }
	a.selected = compiled.shortcuts["F11"].index
	a.perform(wheel.Sound, 1)
	a.wg.Wait()
	if v, _ := s.voiceResult.Load().(string); !strings.Contains(v, noStream.Error()) {
		t.Fatal(v)
	}
}
func TestHyprlandDispatchSyntax(t *testing.T) {
	if got := hyprland.KeyState(false, "F7", "down", "0xabc"); got != "sendkeystate ,F7,down,address:0xabc" {
		t.Fatal(got)
	}
	if got := hyprland.KeyState(true, "F7", "down", "0xabc"); got != `hl.dsp.send_key_state({ mods = "", key = "F7", state = "down", window = "address:0xabc" })` {
		t.Fatal(got)
	}
	if got := hyprland.Shortcut(false, "CTRL", "code:55", "0xabc"); got != "sendshortcut CTRL,code:55,address:0xabc" {
		t.Fatal(got)
	}
	if got := hyprland.Shortcut(true, "CTRL", "code:55", "0xabc"); got != `hl.dsp.send_shortcut({ mods = "CTRL", key = "code:55", window = "address:0xabc" })` {
		t.Fatal(got)
	}
}
func TestHyprlandUnixSocket(t *testing.T) {
	dir := t.TempDir()
	ln, err := net.Listen("unix", filepath.Join(dir, ".socket.sock"))
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		t.Skipf("host disallows Unix listener: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	gotCh := make(chan string, 2)
	go func() {
		for {
			c, e := ln.Accept()
			if e != nil {
				return
			}
			buf := make([]byte, 512)
			n, _ := c.Read(buf)
			req := string(buf[:n])
			gotCh <- req
			if strings.HasPrefix(req, "/dispatch hl.dsp.") {
				_, _ = io.WriteString(c, "ok")
			} else {
				_, _ = io.WriteString(c, "error: invalid")
			}
			c.Close()
		}
	}()
	p := &portal{dir: dir}
	p.lua = p.dispatch("hl.dsp.no_op()") == nil
	if !p.lua {
		t.Fatal("expected Lua mode detection")
	}
	if err := p.dispatch(hyprland.KeyState(p.lua, "F7", "up", "0x123")); err != nil {
		t.Fatal(err)
	}
	if req := <-gotCh; req != "/dispatch hl.dsp.no_op()" {
		t.Fatal(req)
	}
	if req := <-gotCh; req != `/dispatch hl.dsp.send_key_state({ mods = "", key = "F7", state = "up", window = "address:0x123" })` {
		t.Fatal(req)
	}
}
