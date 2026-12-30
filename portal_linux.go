package main

import (
	"bufio"
	"context"
	"encoding/json"
	"example.com/gachiduo/internal/wheel"
	"fmt"
	"github.com/godbus/dbus/v5"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const busName = "org.freedesktop.portal.Desktop"
const portalRoot = dbus.ObjectPath("/org/freedesktop/portal/desktop")
const api = "org.freedesktop.portal.GlobalShortcuts"
const appID = "io.gachiduo.WheelLab"

type dict = map[string]dbus.Variant
type shortcut struct {
	ID      string
	Options dict
}
type portal struct {
	bus     *dbus.Conn
	owner   string
	ch      chan *dbus.Signal
	session dbus.ObjectPath
	dir     string
	socket  net.Conn
	lua     bool
	epoch   atomic.Uint64
	failed  atomic.Bool
}

func (p *portal) close() {
	if p.socket != nil {
		p.socket.Close()
	}
	if p.session != "" {
		ctx, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		p.bus.Object(p.owner, p.session).CallWithContext(ctx, "org.freedesktop.portal.Session.Close", 0)
	}
	p.bus.Close()
}
func (p *portal) request(ctx context.Context, method string, args ...any) (dict, error) {
	var path dbus.ObjectPath
	err := p.bus.Object(p.owner, portalRoot).CallWithContext(ctx, api+"."+method, 0, args...).Store(&path)
	if err != nil {
		return nil, err
	}
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case s := <-p.ch:
			if s == nil || p.closed(s) {
				return nil, fmt.Errorf("portal session lost")
			}
			if s.Sender != p.owner || s.Name != "org.freedesktop.portal.Request.Response" || s.Path != path {
				continue
			}
			var code uint32
			var out dict
			if err := dbus.Store(s.Body, &code, &out); err != nil {
				return nil, err
			}
			if code != 0 {
				return nil, fmt.Errorf("%s failed: %d", method, code)
			}
			return out, nil
		}
	}
}
func (p *portal) closed(s *dbus.Signal) bool {
	if s.Name == "org.freedesktop.DBus.NameOwnerChanged" && s.Sender == "org.freedesktop.DBus" && len(s.Body) == 3 && s.Body[0] == busName && s.Body[1] == p.owner {
		return true
	}
	return s.Sender == p.owner && s.Name == "org.freedesktop.portal.Session.Closed" && s.Path == p.session
}
func openPortal(parent context.Context, bindings [][2]string) (*portal, error) {
	sig := os.Getenv("HYPRLAND_INSTANCE_SIGNATURE")
	if sig == "" || filepath.Base(sig) != sig || !filepath.IsAbs(os.Getenv("XDG_RUNTIME_DIR")) {
		return nil, fmt.Errorf("для -overlay нужен Hyprland")
	}
	dir := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "hypr", sig)
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()
	c, e := dbus.ConnectSessionBus()
	if e != nil {
		return nil, e
	}
	p := &portal{bus: c, ch: make(chan *dbus.Signal, 128), dir: dir}
	ok := false
	defer func() {
		if !ok {
			p.close()
		}
	}()
	c.Signal(p.ch)
	obj := c.Object(busName, portalRoot)
	if e = obj.CallWithContext(ctx, "org.freedesktop.host.portal.Registry.Register", 0, appID, dict{}).Err; e != nil {
		fmt.Fprintln(os.Stderr, "App ID:", e, "— check hyprctl globalshortcuts")
	}
	if e = c.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, busName).Store(&p.owner); e != nil {
		return nil, e
	}
	for _, iface := range []string{api, "org.freedesktop.portal.Request", "org.freedesktop.portal.Session"} {
		if e = c.AddMatchSignal(dbus.WithMatchSender(p.owner), dbus.WithMatchInterface(iface)); e != nil {
			return nil, e
		}
	}
	if e = c.AddMatchSignal(dbus.WithMatchSender("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, busName)); e != nil {
		return nil, e
	}
	token := fmt.Sprintf("gd%d", time.Now().UnixNano())
	ret, e := p.request(ctx, "CreateSession", dict{"handle_token": dbus.MakeVariant("r" + token), "session_handle_token": dbus.MakeVariant(token)})
	if e != nil {
		return nil, e
	}
	switch v := ret["session_handle"].Value().(type) {
	case string:
		p.session = dbus.ObjectPath(v)
	case dbus.ObjectPath:
		p.session = v
	}
	if !p.session.IsValid() || !strings.HasPrefix(string(p.session), string(portalRoot)+"/session/") {
		return nil, fmt.Errorf("invalid session")
	}
	list := []shortcut{}
	for _, b := range bindings {
		list = append(list, shortcut{b[0], dict{"description": dbus.MakeVariant("MorphWheels " + b[0]), "preferred_trigger": dbus.MakeVariant(b[1])}})
	}
	if _, e = p.request(ctx, "BindShortcuts", p.session, list, "", dict{"handle_token": dbus.MakeVariant("b" + token)}); e != nil {
		return nil, e
	}
	p.socket, e = net.DialTimeout("unix", filepath.Join(dir, ".socket2.sock"), time.Second)
	if e != nil {
		return nil, e
	}
	p.lua = p.dispatch("hl.dsp.no_op()") == nil
	go p.watch()
	ok = true
	fmt.Println("Portal active. Check hyprctl globalshortcuts. Ctrl+C exits.")
	return p, nil
}
func (p *portal) watch() {
	defer p.failed.Store(true)
	scan := bufio.NewScanner(p.socket)
	for scan.Scan() {
		name, _, ok := strings.Cut(scan.Text(), ">>")
		if !ok {
			return
		}
		switch name {
		case "activewindowv2", "activewindow", "monitoradded", "monitorremoved", "changefloatingmode", "fullscreen", "workspace", "workspacev2", "focusedmon":
			p.epoch.Add(1)
		}
	}
}
func (p *portal) focus() string {
	conn, e := net.DialTimeout("unix", filepath.Join(p.dir, ".socket.sock"), 150*time.Millisecond)
	if e != nil {
		return ""
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(220 * time.Millisecond))
	if _, e = io.WriteString(conn, "j/activewindow"); e != nil {
		return ""
	}
	var win struct {
		Address string
		Class   string
		PID     int
		Size    []int
	}
	if json.NewDecoder(io.LimitReader(conn, 65536)).Decode(&win) != nil || win.Address == "" || win.PID <= 0 || len(win.Size) != 2 || win.Size[0] < 640 || win.Size[1] < 640 {
		return ""
	}
	exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", win.PID))
	if !strings.EqualFold(filepath.Base(exe), "dota2") && !strings.EqualFold(filepath.Base(exe), "dota2.exe") {
		return ""
	}
	return fmt.Sprintf("%s:%d:%v", win.Address, win.PID, win.Size)
}
func (p *portal) event(s *dbus.Signal) (wheel.Key, bool, bool) {
	if s.Sender != p.owner || s.Path != portalRoot || len(s.Body) < 2 || s.Body[0] != p.session {
		return 0, false, false
	}
	if s.Name != api+".Activated" && s.Name != api+".Deactivated" {
		return 0, false, false
	}
	down := s.Name == api+".Activated"
	switch s.Body[1] {
	case "team":
		return wheel.Team, down, false
	case "all":
		return wheel.All, down, false
	case "sound":
		return wheel.Sound, down, false
	case "cancel":
		return 0, false, down
	}
	return 0, false, false
}

func portalBindings(s *session) ([][2]string, map[string]string) {
	binds := [][2]string{{"cancel", "CTRL+ALT+Escape"}}
	actions := map[string]string{}
	if s == nil {
		return append(binds, [2]string{"all", "F8"}, [2]string{"team", "F10"}, [2]string{"sound", "F11"}), actions
	}
	used := map[string]bool{}
	for idx, r := range s.wheels() {
		if !r.Enabled {
			continue
		}
		for mode, key := range []string{r.Key, r.Random} {
			if key == "" {
				continue
			}
			// Hyprland can retain a global action across pack changes. Reserve
			// the four installer IDs for their exact keys, even if another
			// wheel is disabled, reordered or rebound.
			id := r.Kind
			switch {
			case mode == 1:
				id += "_random"
			case r.Kind == "sound" && key == "F7":
				id = "reactions"
			case r.Kind == "sound" && key == "F11", r.Kind == "team" && key == "F10", r.Kind == "all" && key == "F8":
			default:
				id = fmt.Sprintf("ring%d_%d", idx+1, mode)
			}
			if used[id] {
				id = fmt.Sprintf("ring%d_%d", idx+1, mode)
			}
			used[id] = true
			actions[id] = key
			binds = append(binds, [2]string{id, key})
		}
	}
	return binds, actions
}
