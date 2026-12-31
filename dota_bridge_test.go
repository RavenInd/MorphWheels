package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"example.com/gachiduo/internal/audio"
)

func testBridge(t *testing.T) (inputBridge, string, string) {
	t.Helper()
	root, dir := t.TempDir(), t.TempDir()
	game := filepath.Join(root, "steamapps", "common", "dota 2 beta", "game")
	for _, n := range []string{"bin/win64/dota2.exe", "dota/cfg/config.cfg"} {
		if err := writeAtomic(filepath.Join(game, n), []byte("// game\n")); err != nil {
			t.Fatal(err)
		}
	}
	file, record := makeSteamProfile(t, root, dir, "123", `"LaunchOptions" "-novid"`, steamBasic)
	b, err := resolveBridge([]string{root}, file, record, "123")
	if err != nil {
		t.Fatal(err)
	}
	return b, root, dir
}

func TestDotaBridgeInstall(t *testing.T) {
	closed := func() bool { return true }
	b, root, dir := testBridge(t)
	if err := b.configure(true, func() bool { return false }); err == nil {
		t.Fatal("Steam open")
	}
	for i := 0; i < 2; i++ {
		if err := b.configure(true, closed); err != nil || !b.installed() {
			t.Fatal(err)
		}
	}
	data, err := readSteam(b.file)
	val, _ := launchOptions(data)
	if err != nil || val != "-novid -gamestateintegration +exec mw31_123.cfg" {
		t.Fatal(err, val)
	}
	checkSteamFile(t, b.bootPath(), "// MorphWheels input bridge v1\r\nalias mw31_input_123 \"exec mw31_input_123.cfg\"\r\nbind \"INS\" \"mw31_input_123\"\r\n")
	args := strings.Fields("dota2.exe " + val)
	if !b.launched(args) || b.launched(args[:2]) || b.launched(append(args, "+bind", "INS")) || b.launched(append(args, "+exec", b.name())) {
		t.Fatal("command line")
	}
	ids, err := steamRemovalIDs(dir)
	if err != nil || len(ids) != 1 || ids[0] != "123" {
		t.Fatal(err, ids)
	}
	if err := restoreSteamProfiles(dir, []string{root}, ids, closed); err != nil {
		t.Fatal(err)
	}
	checkSteamFile(t, b.file, vdf(`"LaunchOptions" "-novid"`))
	for _, n := range []string{b.marker, b.bootPath(), b.commandPath()} {
		if _, err := os.Lstat(n); !os.IsNotExist(err) {
			t.Fatal(n, err)
		}
	}
}

func TestDotaBridgeOwnershipAndRecovery(t *testing.T) {
	b, _, _ := testBridge(t)
	closed := func() bool { return true }
	if err := exclusiveFile(b.bootPath(), []byte("user")); err != nil {
		t.Fatal(err)
	}
	if b.configure(true, closed) == nil {
		t.Fatal("overwrote user config")
	}
	checkSteamFile(t, b.bootPath(), "user")
	if err := os.Remove(b.bootPath()); err != nil {
		t.Fatal(err)
	}
	if err := exclusiveFile(b.marker, b.boot()); err != nil {
		t.Fatal(err)
	} // interrupted setup
	if err := b.configure(true, closed); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.bootPath(), []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	if b.configure(false, closed) == nil || b.installed() {
		t.Fatal("accepted edit")
	}
	checkSteamFile(t, b.bootPath(), "edited")
	if err := os.Remove(b.bootPath()); err != nil {
		t.Fatal(err)
	}
	if err := b.configure(false, closed); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`-novid +exec mw31_123.cfg +exec mw31_123.cfg`, `-novid \" +exec mw31_123.cfg \"`, `-novid +exec mw31_123.cfg.bak`} {
		if _, e := b.options([]byte(vdf(`"LaunchOptions" "`+s+`"`)), false, true); e == nil {
			t.Fatal("modified", s)
		}
	}
	if _, e := b.options([]byte(vdf(`"LaunchOptions" "-novid +exec mw31_123.cfg"`)), true, false); e == nil {
		t.Fatal("adopted unowned argument")
	}
}

func TestDotaBridgeConflicts(t *testing.T) {
	b, _, _ := testBridge(t)
	local := t.TempDir()
	for _, s := range []string{`"KEY_INS" "jump"`, `bind "INSERT" "say hi"`, `"Key" "INS"`, `bind "INS" "mw31_input_123; echo bad"`} {
		if e := writeAtomic(filepath.Join(local, "user_keys.vcfg"), []byte(s)); e != nil {
			t.Fatal(e)
		}
		if b.keysFree(local) {
			t.Fatal(s)
		}
	}
	if e := writeAtomic(filepath.Join(local, "user_keys.vcfg"), []byte(`"INS" "mw31_input_123"`)); e != nil || !b.keysFree(local) {
		t.Fatal(e)
	}
	lib := Library{Packs: []Profile{{Wheels: []Ring{{Random: "ALT+INSERT"}}}}}
	if !lib.insertUsed() || (Library{}).insertUsed() {
		t.Fatal("wheel")
	}
	for _, flags := range []string{"dota11", "micdota10", "micdotadota11"} {
		if _, _, _, _, e := wizardOptions(flags); e == nil {
			t.Fatal(flags)
		}
	}
	if _, _, _, s, e := wizardOptions("deskmicforcedota11"); e != nil || !s.dota || !s.steam {
		t.Fatal(e, s)
	}
}

func TestDotaSwitchPlan(t *testing.T) {
	const name = "Microphone (3- HyperX QuadCast S)"
	d := audio.Endpoint{Name: name, ID: testCapture, Input: true}
	for _, old := range []string{"", osMic, name, testCapture} {
		p, ok := switchPlan(voiceConfig{previous: old}, testCapture, []audio.Endpoint{d})
		if !ok || p.unchanged(voiceConfig{previous: "other"}) {
			t.Fatal(old, p)
		}
		if old == name || old == testCapture {
			if p.first != osMic || p.back != old {
				t.Fatal(p)
			}
		} else if p.first != name || p.back != osMic {
			t.Fatal(p)
		}
	}
	for _, bad := range []string{"foo\"", "a;b", "x\ry", "x|y", "a//b", "#other", "a\u2028z", "a\\z", strings.Repeat("ю", 150)} {
		dev := d
		dev.Name = bad
		if _, ok := switchPlan(voiceConfig{}, testCapture, []audio.Endpoint{dev}); ok {
			t.Fatal(bad)
		}
	}
	if _, ok := switchPlan(voiceConfig{previous: "other"}, testCapture, []audio.Endpoint{d}); ok {
		t.Fatal("wrong input")
	}
	if _, ok := switchPlan(voiceConfig{}, testCapture, []audio.Endpoint{d, d}); ok {
		t.Fatal("ambiguous")
	}
}

func TestDotaSwitchCycle(t *testing.T) {
	b, _, _ := testBridge(t)
	if e := b.configure(true, func() bool { return true }); e != nil {
		t.Fatal(e)
	}
	for _, test := range []struct {
		mode, step string
		taps       int
	}{
		{"normal", "applied", 2}, {"cancel after first", "applied", 2}, {"lost focus", "dota_check_input", 1}, {"preflight", "dota_unavailable", 0}, {"tap blocked", "dota_unavailable", 0}, {"custom", "custom_input", 0},
	} {
		t.Run(test.mode, func(t *testing.T) {
			m := &mockAppPolicy{}
			if test.mode == "custom" {
				m.current[0] = "mine"
			}
			c := newTestCycle(t, m)
			plan := dotaSwitch{first: "HyperX", back: osMic}
			var delta time.Duration
			guard := func(back bool) bool { return test.mode != "preflight" && !(back && test.mode == "lost focus") }
			tap := func() bool {
				if test.mode == "tap blocked" {
					return false
				}
				want := plan.command(c.report.Taps == 1)
				if data, err := os.ReadFile(b.commandPath()); err != nil || !bytes.Equal(data, want) {
					t.Fatalf("%q %v", data, err)
				}
				if c.report.Taps == 1 && delta != 5*time.Second {
					t.Fatal(delta)
				}
				if test.mode == "cancel after first" {
					c.allow = func() bool { return false }
				}
				return true
			}
			c.gameSwitch(b, plan, guard, tap, func(d time.Duration) { delta += d })
			if c.report.Step != test.step || c.report.Taps != test.taps || c.report.Restored || c.report.Ready || len(m.writes) > 0 {
				t.Fatal(c.report)
			}
			if _, err := os.Lstat(b.commandPath()); !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if test.taps == 2 {
				stale := c.report
				stale.finish()
				if stale.Step != "no_restart" {
					t.Fatal(stale)
				}
				c.report.observe(discordRestartReturn)
				c.report.observe(discordRestartVerify)
				c.report.observe(discordRestartReady)
				c.report.finish()
				if c.report.Step != "ready" || !c.report.First || !c.report.Second {
					t.Fatal(c.report)
				}
			}
		})
	}
}

func TestDotaHandoff(t *testing.T) {
	now := time.Now()
	route := policyRoute{pid: 44, run: &quadRun{}}
	p := policySchedule{attempts: 1, route: route}
	r := policyReport{Attempt: 1, Step: "no_restart", Restored: true}
	p.done(now, r)
	for _, bad := range []policyReport{{Attempt: 1, Step: "no_restart"}, {Attempt: 1, Step: "one_restart", Restored: true}, {Attempt: 1, Step: "no_restart", Restored: true, First: true}} {
		if p.handoff(now, bad, "123") {
			t.Fatal(bad)
		}
	}
	if p.handoff(now, r, "") || !p.handoff(now, r, "123") {
		t.Fatal(p)
	}
	if p.start(now.Add(time.Second), route, discordRestartWatch, false) || p.start(now.Add(2*time.Second), route, discordRestartWatch, true) || !p.start(now.Add(3*time.Second), route, discordRestartWatch, true) || p.attempts != 2 || p.bridgeAccount != "123" {
		t.Fatal(p)
	}
	p.done(now, policyReport{Method: "dota", Step: "no_restart", Taps: 2})
	if !p.stopped {
		t.Fatal("blind retry")
	}
	p.start(now, route, discordRestartReady, true)
	if p.bridgeAccount != "" || p.stopped || p.attempts != 0 {
		t.Fatal(p)
	}
}

func TestSharedRouteLiveVsHistorical(t *testing.T) {
	s := &Studio{}
	q, _ := testQuad()
	s.quad.Store(q)
	q.captureStats.Store(2 | 1<<8)
	q.discordPhase.Store(discordRestartWatch)
	s.policy.Store(&policyReport{Step: "ready", Ready: true})
	if s.sharedRouteReady() {
		t.Fatal("historical grant")
	}
	s.policy.Store(&policyReport{Step: "no_restart", Attempt: 3})
	q.discordPhase.Store(discordRestartReady)
	if !s.sharedRouteReady() {
		t.Fatal("manual restart hidden")
	}
	s.policyBusy.Store(true)
	if s.sharedRouteReady() {
		t.Fatal("pending rollback")
	}
	s.policyBusy.Store(false)
	q.captureStats.Store(2 | 2<<8)
	if s.sharedRouteReady() {
		t.Fatal("ambiguous SFX")
	}
	q.captureStats.Store(2 | 2<<8 | 1<<16)
	if !s.sharedRouteReady() {
		t.Fatal("targeted")
	}
}
