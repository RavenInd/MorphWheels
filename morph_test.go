package main

import (
	"path/filepath"
	"testing"
)

func TestDisplayMigration(t *testing.T) {
	l, err := defaults()
	if err != nil {
		t.Fatal(err)
	}
	// Only legacy libraries lacked display labels.
	l.StockVersion = 0
	items := l.Packs[0].Wheels[0].Items
	orig := items[0].Text
	items[0].Label = ""
	items[1].Label = "Мой ярлык"
	items[2].Text = "Новая фраза"
	items[2].Label = ""
	file := filepath.Join(t.TempDir(), "library.json")
	if err := saveLibrary(file, l); err != nil {
		t.Fatal(err)
	}
	session, err := loadLibrary(file)
	if err != nil {
		t.Fatal(err)
	}
	updated := session.wheels()[0].Items
	if updated[0].Label != "Линия" || updated[0].Text != orig || updated[1].Label != "Мой ярлык" || updated[2].Label != "" || session.wheels()[0].labels()[2] != "Новая фраза" {
		t.Fatal("migration changed a custom label or message")
	}
}
