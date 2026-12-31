package main

import (
	"example.com/gachiduo/internal/wheel"
	"testing"
)

func TestTransferKeepsQuickShortcut(t *testing.T) {
	s := studioFixture(t)
	before := s.current.Load()
	draft := before.lib
	draft.Packs = append([]Profile(nil), draft.Packs...)
	first := before.wheels()[0]
	first.Random = "F9" // User-assigned, never a factory shortcut.
	next := Ring{Name: "Другое", Kind: "all", Enabled: true, Key: first.Key, Items: []Entry{{Text: "GG"}}}
	draft.Packs[0].Wheels = []Ring{first, next}
	if s.store(draft) == nil || s.current.Load() != before {
		t.Fatal("duplicate replaced an active binding")
	}
	draft.Packs[0].Wheels[0].Key = ""
	if err := s.store(draft); err != nil {
		t.Fatal(err)
	}
	if s.store(before.lib) == nil {
		t.Fatal("stale edit accepted")
	}
	loaded, err := loadLibrary(s.file)
	if err != nil {
		t.Fatal(err)
	}
	s.current.Store(loaded)
	a := &app{live: live{st: s}, overlay: true}
	a.syncLibrary()
	if !a.begin(first.Random, wheel.Point{}) || !a.quickMode || a.selected != 0 {
		t.Fatal("lost original random action")
	}
	a.abort()
	if !a.begin(first.Key, wheel.Point{}) || a.quickMode || a.selected != 1 {
		t.Fatal("new owner not active")
	}
	a.abort()
	old := loaded.lib.Packs[0]
	old.Wheels = append([]Ring(nil), old.Wheels...)
	old.Wheels[0].Random = ""
	if _, err := validProfile(old); err == nil {
		t.Fatal("enabled wheel has no binding")
	}
	old.Wheels[0].Enabled = false
	if _, err := validProfile(old); err != nil {
		t.Fatal(err)
	}
}

func TestNoFactoryF9AndPreserveSavedShortcuts(t *testing.T) {
	all, err := catalogPacks(true)
	if err != nil || len(all) != 5 {
		t.Fatal("missing stock pack", err)
	}
	for _, p := range all {
		t.Run(p.StockID, func(t *testing.T) {
			keys, err := validProfile(p)
			if err != nil || keys["F10"] != (mapping{index: 0}) || keys["F12"] != (mapping{index: 1, random: true}) || p.Wheels[0].Random != "" || p.Wheels[0].Key != "F10" {
				t.Fatal("unexpected factory bindings", keys, err)
			}
			if _, bound := keys["F9"]; bound {
				t.Fatal("F9 assigned by default")
			}
			// Build 33 did not distinguish a default shortcut from an explicit choice.
			for _, saved := range []string{"F9", "CTRL+F6", ""} {
				slot := slotFor(p, 0)
				slot.Controls[0].Random = saved
				reloaded, err := slot.materialize()
				if err != nil || reloaded.Wheels[0].Random != saved {
					t.Fatal("overwrote saved settings", saved, err)
				}
			}
		})
	}
}
