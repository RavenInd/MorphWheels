package main

import (
	"context"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/dotakeys"
	"golang.org/x/sys/windows"
)

const bridgeKey = 45

func gameFront(pid uint32) bool { return gameBlock(pid) == "" }

func gameBlock(pid uint32) string {
	var owner uint32
	h := user("GetForegroundWindow")
	if h == 0 || pid == 0 {
		return "focus"
	}
	_, err := windows.GetWindowThreadProcessId(windows.HWND(h), &owner)
	switch {
	case err != nil || owner != pid || user("GetForegroundWindow") != h:
		return "focus"
	case pressed(bridgeKey):
		return "insert"
	case !modifiersFree():
		return "modifier"
	}
	return ""
}

// Query only the pinned game's launch arguments. Never persist or display them.
// A client installed while the game is running must not tap an unrelated bind.
func launchedBridge(h windows.Handle, b inputBridge) bool {
	buf := make([]uint16, 32784)
	ptr := unsafe.Pointer(&buf[0])
	var n uint32
	if windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, ptr, uint32(len(buf)*2), &n) != nil {
		return false
	}
	size := uint32(unsafe.Sizeof(windows.NTUnicodeString{}))
	header := (*windows.NTUnicodeString)(ptr)
	if n > uint32(len(buf)*2) || n < size || header.Length%2 != 0 || header.Length == 0 || uint32(header.Length) > n-size || header.Buffer != &buf[size/2] {
		return false
	}
	args, e := windows.DecomposeCommandLine(windows.UTF16ToString(buf[size/2 : (size+uint32(header.Length))/2]))
	return e == nil && b.launched(args)
}

func (s *Studio) bridgeKeysFree() bool {
	lib, keys := s.current.Load(), s.bindings.Load()
	if lib == nil || keys == nil || lib.lib.insertUsed() {
		return false
	}
	k := withDefaults(*keys, lib.lib.Options)
	for _, key := range []string{k.TeamPTT, k.PartyPTT, k.TeamChat, k.AllChat} {
		if baseVK(key) == bridgeKey {
			return false
		}
	}
	return true
}

func bridgeRequested(dir string) string {
	id := dotakeys.ActiveSteamUser()
	if !validSteamID.MatchString(id) {
		return ""
	}
	b := inputBridge{id: id}
	if exactBridgeFile(steamRecord(dir, id)+".mw31", b.boot()) {
		return id
	}
	return ""
}

func (c *policyCycle) viaDota(w winPolicy, req policyRequest) {
	c.report.Method = "dota"
	c.report.Step = "dota_unavailable"
	local, id, e := dotakeys.LocalConfig()
	if e != nil || id != req.Account || !validSteamID.MatchString(id) {
		return
	}
	roots := dotakeys.SteamRoots()
	file, e := steamRestorePath(roots, id)
	if e != nil {
		return
	}
	b, e := resolveBridge(roots, file, steamRecord(filepath.Dir(c.record), id), id)
	if e != nil || !b.installed() || !launchedBridge(w.process, b) {
		return
	}
	if !b.keysFree(local) {
		c.report.Step = "dota_conflict"
		return
	}
	v, e := findVoice(local)
	if e != nil {
		c.report.Step = "input_unverified"
		return
	}
	devices, e := audio.List()
	if e != nil {
		c.report.Step = "input_unverified"
		return
	}
	plan, ok := switchPlan(v, req.Input, devices)
	if !ok {
		c.report.Step = "input_unverified"
		return
	}
	guard := func(back bool) bool {
		if back {
			until := time.Now().Add(4 * time.Second)
			for w.alive() && !gameFront(w.pid) && time.Now().Before(until) {
				time.Sleep(60 * time.Millisecond)
			}
		}
		if !w.alive() || !gameFront(w.pid) || dotakeys.ActiveSteamUser() != id || !b.keysFree(local) {
			return false
		}
		current, e := findVoice(local)
		if e != nil || (!back && current.previous != plan.saved) || !plan.unchanged(current) {
			return false
		}
		// Never overwrite another live device selection or follow a changed default.
		live := captureSessions(context.Background())
		if len(live) != 1 || !strings.EqualFold(live[0], req.Input) || !restartDefaults(req.Input) {
			return false
		}
		for role := 0; role <= 1; role++ {
			val, ok := c.read(role)
			if !ok || val != "" {
				return false
			}
		}
		return true
	}
	tap := func() bool {
		return w.alive() && gameFront(w.pid) && sendKeys(button(bridgeKey, true), button(bridgeKey, false)) == nil
	}
	c.gameSwitch(b, plan, guard, tap, time.Sleep)
}
