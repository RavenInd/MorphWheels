package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSteamSessionOrder(t *testing.T) {
	for _, tc := range []struct {
		result            string
		failStart, manual bool
		expected          string
	}{
		{"on", false, false, "closing shutdown editing apply opening launch restored"},
		{"write", false, false, "closing shutdown editing apply opening launch restored"},
		{"on", true, false, "closing shutdown editing apply opening launch failed"},
		{"busy", false, true, "closing shutdown editing apply restored"},
	} {
		var log []string
		add := func(s string) { log = append(log, s) }
		a := steamActivity{pid: "111"}
		c := steamCycle{
			observe:  func() steamActivity { return a },
			progress: add,
			start: func(shutdown bool) error {
				if shutdown {
					add("shutdown")
					a = steamActivity{}
					return nil
				}
				add("launch")
				if tc.failStart {
					return errors.New("not found")
				}
				a.pid = "222"
				return nil
			},
			interval: time.Microsecond, timeout: time.Second, launchTimeout: time.Second,
		}
		got := c.run(func() string {
			if !a.idle() {
				t.Fatal("Steam is still active")
			}
			add("apply")
			if tc.manual {
				a.pid = "333"
			}
			return tc.result
		})
		if got != tc.result || strings.Join(log, " ") != tc.expected {
			t.Fatalf("%s %v", got, log)
		}
	}
}
func TestSteamSessionGuard(t *testing.T) {
	for _, tc := range []struct {
		a            steamActivity
		result       string
		edits, exits int
	}{
		{steamActivity{}, "on", 1, 0},
		{steamActivity{pid: "1", game: true}, "game", 0, 0},
		{steamActivity{game: true}, "game", 0, 0},
		{steamActivity{pid: "1", unknown: true}, "busy", 0, 0},
		{steamActivity{helper: true}, "busy", 0, 0},
		{steamActivity{pid: "1"}, "timeout", 0, 1},
	} {
		exits, edits := 0, 0
		c := steamCycle{observe: func() steamActivity { return tc.a }, progress: func(string) {},
			start: func(shutdown bool) error {
				if !shutdown {
					t.Fatal("unexpected restart")
				}
				exits++
				return nil
			}}
		got := c.run(func() string { edits++; return "on" })
		if got != tc.result || exits != tc.exits || edits != tc.edits {
			t.Fatalf("got %s %d %d for %+v", got, edits, exits, tc)
		}
	}
}
func TestSteamSessionNoConcurrentEdit(t *testing.T) {
	calls := 0
	c := steamCycle{progress: func(string) {}, start: func(bool) error { return nil },
		observe: func() steamActivity {
			calls++
			if calls < 3 {
				return steamActivity{pid: "42"}
			}
			if calls == 3 {
				return steamActivity{}
			}
			return steamActivity{pid: "43"}
		}, quiet: time.Second, timeout: 10 * time.Second}
	if got := c.run(func() string { t.Fatal("edited while Steam restarted"); return "" }); got != "busy" {
		t.Fatal(got)
	}
}
func TestSteamIdentity(t *testing.T) {
	root := t.TempDir()
	proc := t.TempDir()
	base := filepath.Join(proc, "31")
	autoWrite(t, filepath.Join(base, "comm"), "steam\n")
	exe := filepath.Join(root, "ubuntu12_32/steam")
	autoWrite(t, exe, "client")
	if e := os.Symlink(exe, filepath.Join(base, "exe")); e != nil {
		t.Fatal(e)
	}
	if a := steamActivityAt(proc, root); a.pid != "31" || a.unknown || a.game {
		t.Fatal(a)
	}
	if a := steamActivityAt(proc, t.TempDir()); !a.unknown {
		t.Fatal("accepted another Steam root")
	}
	autoWrite(t, filepath.Join(base, "stat"), "31 (steam) Z 1 0")
	if !steamActivityAt(proc, root).idle() {
		t.Fatal("zombie")
	}
	autoWrite(t, filepath.Join(proc, "45/comm"), "other-title")
	if err := os.Symlink("/games/steamapps/common/Another game/bin", filepath.Join(proc, "45/cwd")); err != nil {
		t.Fatal(err)
	}
	if !steamActivityAt(proc, root).game {
		t.Fatal("did not guard another game")
	}
	if inSteamGame("/games/steamapps/common/SteamLinuxRuntime_sniper/bin") {
		t.Fatal("runtime mistaken for game")
	}
}
func TestSteamLauncherSelection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	flat := filepath.Join(home, ".var/app/com.valvesoftware.Steam/.local/share/Steam")
	if e := os.MkdirAll(flat, 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", home)
	if _, e := findSteamLauncher(flat); e == nil {
		t.Fatal("missing launcher")
	}
	for _, name := range []string{"steam", "flatpak"} {
		if e := os.WriteFile(filepath.Join(home, name), []byte("fixture"), 0700); e != nil {
			t.Fatal(e)
		}
	}
	l, e := findSteamLauncher(flat)
	if e != nil || filepath.Base(l.path) != "flatpak" || strings.Join(l.args, " ") != "run com.valvesoftware.Steam" {
		t.Fatal(l, e)
	}
	l, e = findSteamLauncher(filepath.Join(home, ".local/share/Steam"))
	if e != nil || filepath.Base(l.path) != "steam" || len(l.args) > 0 {
		t.Fatal(l, e)
	}
}
