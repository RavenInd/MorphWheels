package main

import (
	"context"
	"example.com/gachiduo/internal/wheel"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalGameGate(t *testing.T) {
	s := studioFixture(t)
	s.game.Store(true)
	s.gate = &matchGate{token: "event"}
	a := &app{live: live{st: s}, overlay: true, done: make(chan result, 16)}
	a.syncLibrary()
	sent := 0
	a.deliver = func(wheel.Key, string, string) error { sent++; return nil }
	p := wheel.Point{Y: -210}
	hot := "CTRL+F6"
	post := func(key, state, activity, team string, hero, age, code int, allow bool) {
		t.Helper()
		body := fmt.Sprintf(`{"auth":{"token":%q},"provider":{"appid":570,"timestamp":%d},"map":{"game_state":"DOTA_GAMERULES_STATE_%s","matchid":"0"},"player":{"activity":%q,"team_name":%q},"hero":{"id":%d}}`, key, time.Now().Unix()-int64(age), state, activity, team, hero)
		req := httptest.NewRequest("POST", "http://"+s.host+"/gsi", strings.NewReader(body))
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != code || s.matchAllowed() != allow {
			t.Fatalf("%s · %s · %s · %d", state, activity, s.matchStatus(), w.Code)
		}
	}
	if a.begin(hot, p) || a.begin("MOUSE5", p) {
		t.Fatal("enabled without signal")
	}
	post("secret", "GAME_IN_PROGRESS", "playing", "radiant", 1, 0, 403, false)
	post("event", "PRE_GAME", "playing", "dire", 8, 0, 200, true)
	if !a.begin(hot, wheel.Point{}) {
		t.Fatal("practice blocked")
	}
	a.move(p)
	post("event", "GAME_IN_PROGRESS", "menu", "dire", 8, 0, 200, false)
	a.finish(hot, p, true)
	if sent != 0 || a.begin(hot, p) || a.begin("MOUSE5", p) {
		t.Fatal("menu enabled")
	}
	post("event", "GAME_IN_PROGRESS", "playing", "radiant", 1, 0, 200, true)
	if !a.begin("MOUSE5", p) {
		t.Fatal("quick blocked")
	}
	post("event", "POST_GAME", "playing", "radiant", 1, 0, 200, false)
	a.finish("MOUSE5", p, true)
	if sent != 0 {
		t.Fatal("stale quick")
	}
	post("event", "HERO_SELECTION", "playing", "radiant", 1, 0, 200, false)
	post("event", "GAME_IN_PROGRESS", "playing", "spectator", 1, 0, 200, false)
	post("event", "GAME_IN_PROGRESS", "playing", "dire", 0, 0, 200, false)
	post("event", "GAME_IN_PROGRESS", "playing", "dire", 1, 10, 400, false)
	post("event", "GAME_IN_PROGRESS", "playing", "dire", 1, 0, 200, true)
	if !a.begin(hot, wheel.Point{}) {
		t.Fatal("normal match blocked")
	}
	a.move(p)
	a.finish(hot, p, true)
	if sent != 1 {
		t.Fatal("delivery count", sent)
	}
	s.game.Store(false)
	if s.matchAllowed() {
		t.Fatal("enabled without process")
	}
	s.game.Store(true)
	s.gate.latest.Store(&matchSample{time.Now().Add(-gsiTTL), true})
	if s.matchAllowed() {
		t.Fatal("heartbeat expired")
	}
}
func TestGSIConfigOwnership(t *testing.T) {
	steam, lib := t.TempDir(), t.TempDir()
	root := filepath.Join(lib, "steamapps", "common", "dota 2 beta", "game")
	cfg := filepath.Join(root, "dota", "cfg")
	bin := filepath.Join(root, "bin", "win64")
	for _, d := range []string{cfg, bin, filepath.Join(steam, "steamapps")} {
		if e := os.MkdirAll(d, 0755); e != nil {
			t.Fatal(e)
		}
	}
	write := func(path, data string) {
		t.Helper()
		if e := os.WriteFile(path, []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write(filepath.Join(steam, "steamapps", "libraryfolders.vdf"), fmt.Sprintf(`"path" %q`, lib))
	write(filepath.Join(bin, "dota2.exe"), "test")
	roots := []string{steam}
	key, e := setupGSI(roots, false)
	if e != nil || len(key) != 48 {
		t.Fatal("config creation", e)
	}
	if k, e := setupGSI(roots, false); e != nil || key != k {
		t.Fatal("unstable key", e)
	}
	path := filepath.Join(cfg, "gamestate_integration", gsiFile)
	if _, e := setupGSI(roots, true); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("did not clean up")
	}
	write(path, gsiConfig(key)+"// custom")
	for _, remove := range []bool{false, true} {
		if _, e := setupGSI(roots, remove); e == nil {
			t.Fatal("modified file accepted")
		}
		if b, _ := os.ReadFile(path); string(b) != gsiConfig(key)+"// custom" {
			t.Fatal("modified file lost")
		}
	}
}
func TestProcessLifecycle(t *testing.T) {
	var c gameCycle
	for _, step := range []struct {
		pid                uint32
		known, start, exit bool
	}{
		{0, true, false, false}, {0, true, false, false}, {12, true, true, false}, {12, true, false, false},
		{0, true, false, false}, {0, false, false, false}, {0, true, false, false}, {13, true, true, false},
		{0, true, false, false}, {0, true, false, true},
	} {
		a, b := c.observe(step.pid, step.known)
		if a != step.start || b != step.exit {
			t.Fatal(step)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := &Studio{ctx: ctx, exit: cancel, gate: &matchGate{}}
	n := 0
	go s.followDota(func() (uint32, bool) {
		n++
		if n == 2 {
			return 4, true
		}
		return 0, true
	}, time.Millisecond, 0)
	select {
	case <-ctx.Done():
		if !s.leaving() || s.game.Load() {
			t.Fatal("bad shutdown")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("did not exit")
	}
}

func TestJoinOncePerDotaProcess(t *testing.T) {
	var seen uint32
	offline := func() bool { return false }
	online := func() bool { return true }
	if shouldJoin(&seen, 0, true, offline) || !shouldJoin(&seen, 123, true, offline) || shouldJoin(&seen, 123, true, offline) {
		t.Fatal("launch count")
	}
	if shouldJoin(&seen, 0, false, offline) || shouldJoin(&seen, 123, true, offline) {
		t.Fatal("uncertain enumeration")
	}
	if shouldJoin(&seen, 124, true, online) || shouldJoin(&seen, 124, true, offline) {
		t.Fatal("restarted after manual close")
	}
	if shouldJoin(&seen, 0, true, offline) || !shouldJoin(&seen, 124, true, offline) {
		t.Fatal("new game")
	}
}
