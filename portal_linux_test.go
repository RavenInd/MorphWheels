package main

import (
	"net"
	"testing"
	"time"

	"example.com/gachiduo/internal/hyprland"
	"example.com/gachiduo/internal/wheel"
	"github.com/godbus/dbus/v5"
)

func TestPortalFilters(t *testing.T) {
	p := portal{owner: ":1.30", session: "/s/1"}
	sig := &dbus.Signal{Name: api + ".Activated", Path: portalRoot, Sender: p.owner, Body: []any{p.session, "team", uint64(31), dict{}}}
	if key, down, esc := p.event(sig); key != wheel.Team || !down || esc {
		t.Fatal("activation")
	}
	sig.Name = api + ".Deactivated"
	if key, down, _ := p.event(sig); key != wheel.Team || down {
		t.Fatal("release")
	}
	sig.Body[0] = dbus.ObjectPath("/s/old")
	if key, _, _ := p.event(sig); key != 0 {
		t.Fatal("stale session")
	}
	sig.Body[0] = p.session
	sig.Sender = "another"
	if key, _, _ := p.event(sig); key != 0 {
		t.Fatal("wrong sender")
	}
}
func TestIPC(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	p := &portal{socket: a}
	go p.watch()
	b.Write([]byte("windowtitle>>ignored\nactivewin"))
	b.Write([]byte("dowv2>>123\nactivewindowv2>>456\n"))
	b.Close()
	for i := 0; i < 200 && !p.failed.Load(); i++ {
		time.Sleep(time.Millisecond)
	}
	if !p.failed.Load() || p.epoch.Load() != 2 {
		t.Fatal("focus change or EOF not handled")
	}
}

func TestHyprlandInputTransports(t *testing.T) {
	for _, lua := range []bool{true, false} {
		for _, key := range []string{"", "a,b", "v;", "mouse:123", "code:999", "a\""} {
			if hyprland.KeyState(lua, key, "up", "0xab") != "" || hyprland.Shortcut(lua, "", key, "0xab") != "" {
				t.Fatal("invalid key", key)
			}
		}
		if hyprland.KeyState(lua, "v", "jump", "0xab") != "" || hyprland.Shortcut(lua, "", "v", "bad") != "" || hyprland.Shortcut(lua, "ALT", "v", "0xab") != "" {
			t.Fatal("invalid state, address or modifiers")
		}
		if hyprland.KeyState(lua, "mouse:276", "down", "0xab") == "" || hyprland.Shortcut(lua, "CTRL", "code:55", "0xab") == "" {
			t.Fatal("rejected valid input")
		}
	}
}
