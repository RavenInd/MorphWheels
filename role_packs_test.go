package main

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestRolePackMigration(t *testing.T) {
	l, err := defaults()
	if err != nil {
		t.Fatal(err)
	}
	if !l.RolePackNames || l.Packs[0].Name != "Саппорт" || l.Packs[1].Name != "Кор" {
		t.Fatal("unexpected default packs")
	}
	l.RolePackNames = false
	l.Packs[0].Name = "Черный Мастер +"
	l.Packs[1].Name = "Белый мастер +"
	l.Packs[1].Wheels[0].Key = "F6"
	l.Packs[1].Wheels[0].Items[0].Text = "Моя фраза"
	l.Packs[1].Wheels[1].Items[0].Gain = 38
	l.Packs = append(l.Packs, Profile{Name: "Чёрный мастер"}, Profile{Name: "Белый мастер"})
	l.Active = 1
	l.Revision = 52
	file := filepath.Join(t.TempDir(), "library.json")
	if err := saveLibrary(file, l); err != nil {
		t.Fatal(err)
	}
	got, err := loadLibrary(file)
	if err != nil {
		t.Fatal(err)
	}
	l.RolePackNames = true
	l.Packs[0].Name = "Саппорт"
	l.Packs[1].Name = "Кор"
	if !reflect.DeepEqual(got.lib, l) || got.shortcuts["F6"] != (mapping{index: 0}) {
		t.Fatal("unexpected changes to packs, audio, options or active bindings")
	}
	// An intentional rename after the upgrade must survive future starts.
	got.lib.Packs[0].Name = "Чёрный мастер +"
	if err := saveLibrary(file, got.lib); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadLibrary(file)
	if err != nil || !reflect.DeepEqual(got.lib, reloaded.lib) {
		t.Fatal("migration repeated after saving", err)
	}
}

func TestRolePackNameConflicts(t *testing.T) {
	for _, tt := range []struct{ before, after []string }{
		{[]string{"Белый мастер", "Чёрный мастер"}, []string{"Кор", "Саппорт"}},
		{[]string{"Черный мастер", "Мой Кор"}, []string{"Саппорт", "Мой Кор"}},
		{[]string{"Чёрный мастер +", " САППОРТ ", "Белый Мастер +"}, []string{"Чёрный мастер +", " САППОРТ ", "Кор"}},
		{[]string{"кор", "Белый мастер +", "Чёрный мастер + +"}, []string{"кор", "Белый мастер +", "Чёрный мастер + +"}},
		{[]string{"Черный Мастер ++", "Белый мастер ++"}, []string{"Черный Мастер ++", "Белый мастер ++"}},
	} {
		var l Library
		for _, name := range tt.before {
			l.Packs = append(l.Packs, Profile{Name: name})
		}
		migrateRolePackNames(&l)
		for i, want := range tt.after {
			if l.Packs[i].Name != want {
				t.Errorf("%q, pack %d got %q, want %q", tt.before, i, l.Packs[i].Name, want)
			}
		}
	}
}
