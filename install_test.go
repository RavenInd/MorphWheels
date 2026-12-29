package main

import (
	"example.com/gachiduo/internal/dotakeys"
	"example.com/gachiduo/internal/wheel"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstall(t *testing.T) {
	src, local := t.TempDir(), t.TempDir()
	files := append([]string{}, assets...)
	files = append(files, "packs/black/audio/test.wav", "packs/white/audio/test.wav", "unrelated.txt")
	for _, name := range files {
		path := filepath.Join(src, name)
		if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(path, []byte("sample"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	dest, e := installBundle(src, local)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(dest, "unrelated.txt")); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	if _, e := installBundle(src, local); e == nil {
		t.Fatal("overwritten")
	}
	if b, e := os.ReadFile(filepath.Join(dest, "MorphWheelsClient.exe")); e != nil || string(b) != "sample" {
		t.Fatal(e)
	}
	if _, e := installBundle(t.TempDir(), t.TempDir()); e == nil {
		t.Fatal("empty package installed")
	}
}
func TestBindingHints(t *testing.T) {
	a := testApp(t)
	a.overlay = true
	a.bindings = dotakeys.Keys{TeamPTT: "MOUSE5", PartyPTT: "MOUSE4", TeamChat: "ENTER", AllChat: "SHIFT+ENTER"}
	a.init()
	if a.dial[wheel.Sound].Hint != "PTT команды · MOUSE5" || a.dial[wheel.All].Hint != "Чат · SHIFT+ENTER" || a.dial[wheel.Team].Hint != "Чат · ENTER" {
		t.Fatal("wrong hint")
	}
	a.down(wheel.Sound, wheel.Point{})
	a.move(wheel.Point{Y: -210})
	if a.draw() == nil {
		t.Fatal("no frame")
	}
	a.abort()
}
func TestWizardChoices(t *testing.T) {
	for i := 0; i < 4; i++ {
		flags := fmt.Sprintf("%02b", i)
		v, e := parseChoices(flags)
		if e != nil || v.startup != (i&2 != 0) || v.steam != (i&1 != 0) {
			t.Fatal(flags, v, e)
		}
	}
	for _, bad := range []string{"", "0", "000", "111", "12", "0000", "011 ", "011-d", "120", "1α"} {
		if _, e := parseChoices(bad); e == nil {
			t.Fatal(bad)
		}
	}
}
func TestWizardUpgrade(t *testing.T) {
	src, local := t.TempDir(), t.TempDir()
	prior := filepath.Join(local, "MorphWheels", "0.16.0")
	if e := os.MkdirAll(prior, 0700); e != nil {
		t.Fatal(e)
	}
	old := filepath.Join(prior, "MorphWheels.exe")
	if e := os.WriteFile(old, []byte("old"), 0600); e != nil {
		t.Fatal(e)
	}
	for _, name := range assets {
		if strings.HasSuffix(name, ".cmd") {
			t.Fatal(name)
		}
		if e := os.WriteFile(filepath.Join(src, name), []byte("test"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	dest, e := ensureBundle(src, local)
	if e != nil || dest != filepath.Join(local, "MorphWheels", version) {
		t.Fatal(dest, e)
	}
	if _, e = ensureBundle(src, local); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(old); e != nil || string(b) != "old" {
		t.Fatal("old version changed")
	}
	other := filepath.Join(dest, "MorphWheelsClient.exe")
	if e := os.WriteFile(other, []byte("diff"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = ensureBundle(src, local); e == nil {
		t.Fatal("mismatching package accepted")
	}
	if b, e := os.ReadFile(other); e != nil || string(b) != "diff" {
		t.Fatal("changed package overwritten")
	}
	if e := os.Remove(filepath.Join(src, "MorphWheelsClient.exe")); e != nil {
		t.Fatal(e)
	}
	fail := t.TempDir()
	if _, e = ensureBundle(src, fail); e == nil {
		t.Fatal("partial install")
	}
	files, e := os.ReadDir(filepath.Join(fail, "MorphWheels"))
	if e != nil || len(files) != 0 {
		t.Fatal("staging left behind", files, e)
	}
}

func TestUpdateShortcuts(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, version, "MorphWheels.exe")
	old := filepath.Join(dir, "0.21.1", "MorphWheels.exe")
	if !ownShortcut(target, "", old, "") || !ownShortcut(target, "-play-dota", old, "-play-dota") {
		t.Fatal("missed previous version")
	}
	for _, path := range []string{filepath.Join(dir, "custom", "MorphWheels.exe"), filepath.Join(dir, version, "other.exe"), filepath.Join(t.TempDir(), "0.21.1", "MorphWheels.exe")} {
		if ownShortcut(target, "", path, "") {
			t.Fatal("foreign shortcut", path)
		}
	}
	if ownShortcut(target, "", old, "-play-dota") {
		t.Fatal("user modified arguments")
	}
}
