package main

import (
	"context"
	"fmt"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func fatalNotice(message string) { fmt.Fprintln(os.Stderr, message) }
func copyText(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wl-copy", "--type", "text/plain;charset=utf-8")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

type indicator struct{ s *Studio }

func (t indicator) Activate(x, y int32) *dbus.Error    { go openPanel(t.s.url); return nil }
func (t indicator) ContextMenu(x, y int32) *dbus.Error { return t.Activate(x, y) }
func (t indicator) SecondaryActivate(x, y int32) *dbus.Error {
	t.s.pause(!t.s.paused.Load())
	return nil
}
func (t indicator) Scroll(delta int32, axis string) *dbus.Error { return nil }
func linuxTray(s *Studio) func() {
	c, e := dbus.ConnectSessionBus()
	if e != nil {
		return func() {}
	}
	const iface = "org.kde.StatusNotifierItem"
	const path = dbus.ObjectPath("/StatusNotifierItem")
	name := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
	if _, e = c.RequestName(name, dbus.NameFlagDoNotQueue); e != nil {
		c.Close()
		return func() {}
	}
	c.Export(indicator{s}, path, iface)
	_, e = prop.Export(c, path, prop.Map{iface: {
		"Category": {Value: "ApplicationStatus"}, "Id": {Value: "MorphWheels"}, "Status": {Value: "Active"}, "Title": {Value: "MorphWheels"}, "IconName": {Value: "morphwheels"}, "ItemIsMenu": {Value: false},
	}})
	if e == nil {
		ctx, cancel := context.WithTimeout(s.ctx, 1500*time.Millisecond)
		defer cancel()
		c.Object("org.kde.StatusNotifierWatcher", "/StatusNotifierWatcher").CallWithContext(ctx, "org.kde.StatusNotifierWatcher.RegisterStatusNotifierItem", 0, name)
	}
	return func() { c.Close() }
}
func gameRunning() bool { return runningDotaPID() != 0 }
func runningDotaPID() uint32 {
	ds, _ := os.ReadDir("/proc")
	for _, d := range ds {
		if d.Name()[0] < '0' || d.Name()[0] > '9' {
			continue
		}
		name, e := os.Readlink("/proc/" + d.Name() + "/exe")
		if e == nil && (filepath.Base(name) == "dota2" || strings.EqualFold(filepath.Base(name), "dota2.exe")) {
			if pid, err := strconv.ParseUint(d.Name(), 10, 32); err == nil {
				return uint32(pid)
			}
		}
	}
	return 0
}
