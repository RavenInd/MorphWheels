package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/gachiduo/internal/dotakeys"
)

func autoWrite(t *testing.T, file, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}
func autoRead(t *testing.T, file string) string {
	t.Helper()
	b, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func autoPlayer(t *testing.T, root, id, value string) string {
	t.Helper()
	dir := filepath.Join(root, "userdata", id)
	file := filepath.Join(dir, "config/localconfig.vdf")
	autoWrite(t, file, value)
	autoWrite(t, filepath.Join(dir, "570/remote/cfg/x"), "")
	game := filepath.Join(root, "steamapps/common/dota 2 beta/game")
	autoWrite(t, filepath.Join(game, "bin/linuxsteamrt64/dota2"), "")
	autoWrite(t, filepath.Join(game, "dota/cfg/custom.cfg"), "preserved")
	return file
}
func TestNixSteamSetup(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, ".local/share/Steam")
	orig := vdf("\"LaunchOptions\" \"-novid -language russian\"")
	path := autoPlayer(t, root, "123", orig)
	alias := filepath.Join(home, ".steam/steam")
	os.MkdirAll(filepath.Dir(alias), 0700)
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	players := steamPlayers(dotakeys.SteamRoots())
	if len(players) != 1 {
		t.Fatal("aliases duplicated", players)
	}
	closed := func() bool { return true }
	open := func() bool { return false }
	if steamSetup(players, state, "", false, closed) != "pending" || steamSetup(players, state, "", true, open) != "busy" || autoRead(t, path) != orig {
		t.Fatal("modified during read or with Steam open")
	}
	for range 2 {
		if got := steamSetup(players, state, "", true, closed); got != "on" {
			t.Fatal(got)
		}
		if steamSetup(players, state, "", false, closed) != "on" {
			t.Fatal("readback")
		}
		if autoRead(t, path) != strings.Replace(orig, "-language russian", "-language russian "+gsiFlag, 1) {
			t.Fatal("other fields changed")
		}
	}
	if undoFlags(players, state, open) == nil || autoRead(t, path) == orig {
		t.Fatal("editing open Steam")
	}
	if undoFlags(players, state, closed) != nil || autoRead(t, path) != orig {
		t.Fatal("rollback")
	}
}
func TestNixProfiles(t *testing.T) {
	dir, state := t.TempDir(), t.TempDir()
	root := filepath.Join(dir, ".var/app/com.valvesoftware.Steam/.local/share/Steam")
	t.Setenv("HOME", dir)
	text := vdf("")
	a := autoPlayer(t, root, "122", text)
	b := autoPlayer(t, root, "923", text)
	players := steamPlayers(dotakeys.SteamRoots())
	closed := func() bool { return true }
	if len(players) != 2 || steamSetup(players, state, "", true, closed) != "multiple" || autoRead(t, a) != text || autoRead(t, b) != text {
		t.Fatal("ambiguous profile")
	}
	if steamSetup(players, state, "923", true, closed) != "on" || autoRead(t, a) != text || !strings.Contains(autoRead(t, b), gsiFlag) {
		t.Fatal("wrong target")
	}
	if e := undoFlags(players, state, closed); e != nil || autoRead(t, b) != text {
		t.Fatal(e)
	}
}
func TestNixCustomLaunch(t *testing.T) {
	root, state := t.TempDir(), t.TempDir()
	for _, tc := range []struct{ opts, want string }{{"-novid -GAMESTATEINTEGRATION", "on"}, {"gamescope -- %command%", "custom"}} {
		orig := vdf("\"LaunchOptions\" \"" + tc.opts + "\"")
		path := autoPlayer(t, root, "22", orig)
		players := steamPlayers([]string{root})
		closed := func() bool { return true }
		if v := steamSetup(players, state, "", true, closed); v != tc.want {
			t.Fatal(v)
		}
		if e := undoFlags(players, state, closed); e != nil || autoRead(t, path) != orig {
			t.Fatal("changed custom data")
		}
	}
}
func TestNixStartup(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("XDG_STATE_HOME", filepath.Join(base, "custom state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "custom config"))
	t.Setenv("XDG_RUNTIME_DIR", "")
	stable := filepath.Join(nixState(), "current/bin/morphwheels")
	autoWrite(t, stable, "")
	t.Setenv("GACHIDUO_LAUNCHER", stable)
	entries, e := loginEntries()
	if e != nil {
		t.Fatal(e)
	}
	if loginSetup(false) != "blocked" || loginSetup(true) != "on" || loginSetup(true) != "on" {
		t.Fatal("login")
	}
	for _, s := range entries {
		if v, e := s.current(); e != nil || v != s.body {
			t.Fatalf("%s %v", s.path, e)
		}
	}
	if setStartup(false) != nil || loginSetup(true) != "off" {
		t.Fatal("opt out was not preserved")
	}
	for _, s := range entries {
		if _, e := os.Lstat(s.path); !os.IsNotExist(e) {
			t.Fatal("still active")
		}
	}
	if setStartup(true) != nil || loginSetup(false) != "on" {
		t.Fatal("enable")
	}
	autoWrite(t, entries[0].path, "personal")
	if loginSetup(true) != "blocked" || setLoginFiles(entries, false) == nil || autoRead(t, entries[0].path) != "personal" {
		t.Fatal("custom file lost")
	}
}
func TestNixProcessGuard(t *testing.T) {
	proc := t.TempDir()
	for _, comm := range []string{"steam", "steamwebhelper", "dota2", "steam.sh", "steam.exe"} {
		autoWrite(t, filepath.Join(proc, "100/comm"), comm+"\n")
		if steamClosedAt(proc) {
			t.Fatal(comm)
		}
	}
	autoWrite(t, filepath.Join(proc, "100/comm"), "my-steam-tools\n")
	if !steamClosedAt(proc) {
		t.Fatal("false positive")
	}
}
