package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/gachiduo/internal/bundle"
)

func TestCheckPayload(t *testing.T) {
	assets := bundle.Files()
	dir := t.TempDir()
	if got := payload(dir); got != "нет, папка осталась" {
		t.Fatal(got)
	}
	h := sha256.New()
	for _, name := range assets {
		b := []byte("preview " + name)
		x := sha256.Sum256(b)
		h.Write(x[:])
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	oldExpected, oldPrevious := expected, previous
	defer func() { expected, previous = oldExpected, oldPrevious }()
	previous = hex.EncodeToString(h.Sum(nil))
	if got := payload(dir); !strings.HasPrefix(got, "Build 27") {
		t.Fatal(got)
	}
	expected, previous = previous, ""
	if got := payload(dir); !strings.HasPrefix(got, "Build 28") {
		t.Fatal(got)
	}
	f := filepath.Join(dir, assets[0])
	if err := os.WriteFile(f, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := payload(dir); !strings.HasPrefix(got, "другая") {
		t.Fatal(got)
	}
	if err := os.Remove(f); err != nil {
		t.Fatal(err)
	}
	if got := payload(dir); !strings.HasSuffix(got, "6/7") {
		t.Fatal(got)
	}
}
