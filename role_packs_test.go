package main

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestRolePackMigration(t *testing.T) {
	l, e := defaults()
	if e != nil {
		t.Fatal(e)
	}
	l.RolePackNames = false
	l.StockVersion = 0
	l.Packs[0].Name = "Черный Мастер +"
	l.Packs[1].Name = "Белый мастер +"
	l.Packs[1].Wheels[0].Key = "F6"
	l.Packs[1].Wheels[0].Items[0].Text = "Моя фраза"
	l.Packs[1].Wheels[1].Items[0].Gain = 38
	l.Packs = append(l.Packs, Profile{Name: "Чёрный мастер"}, Profile{Name: "Белый мастер"})
	for i := range l.Packs {
		l.Packs[i].StockID = ""
	}
	l.Active = 1
	l.Revision = 52
	file := filepath.Join(t.TempDir(), "library.json")
	if e = saveLibrary(file, l); e != nil {
		t.Fatal(e)
	}
	old, e := loadLibrary(file)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(old.lib, l) {
		t.Fatal("reading a file should not rename by title")
	}
	s, e := upgradeStock(old)
	if e != nil {
		t.Fatal(e)
	}
	if s.lib.Packs[0].Name != "Саппорт" || !reflect.DeepEqual(s.lib.Packs[1], l.Packs[1]) || s.lib.Active != 1 || s.shortcuts["F6"] != (mapping{index: 0}) || len(s.lib.Packs) != 6 {
		t.Fatal("edited pack renamed or displaced")
	}
	if e = saveLibrary(file, s.lib); e != nil {
		t.Fatal(e)
	}
	again, e := loadLibrary(file)
	if e != nil || !reflect.DeepEqual(again.lib, s.lib) {
		t.Fatal("changed at restart", e)
	}
}

func TestRolePackNameConflicts(t *testing.T) {
	for _, name := range []string{"Белый мастер", "Чёрный мастер", "Черный мастер", "Белый Мастер +", "Черный Мастер ++", "Белый мастер ++", "Кор", " САППОРТ "} {
		l, e := defaults()
		if e != nil {
			t.Fatal(e)
		}
		l.Packs = []Profile{{Name: name}}
		l.StockVersion = 0
		got, e := refreshStock(l, true)
		if e != nil || len(got.Packs) != 4 || got.Packs[0].StockID != "" || got.Packs[0].Name != name {
			t.Fatal(name, e)
		}
	}
}
