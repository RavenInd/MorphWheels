package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"example.com/gachiduo/internal/bundle"
)

func TestAPOStaging(t *testing.T) {
	old := audioPackagePin
	defer func() { audioPackagePin = old }()
	audioPackagePin = ""
	src, local := t.TempDir(), t.TempDir()
	put := func(dir, name, value string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range assets {
		put(src, n, n)
	}
	if err := verifyAudioBundle(src); err != nil {
		t.Fatal(err)
	}
	sum := sha256.New()
	for _, n := range audioFiles {
		put(src, n, n)
		v := sha256.Sum256([]byte(n))
		sum.Write(v[:])
	}
	if _, err := ensureBundle(src, local); err == nil {
		t.Fatal("default build accepted extra INF/CAT")
	}
	audioPackagePin = hex.EncodeToString(sum.Sum(nil))
	for _, n := range audioFiles {
		put(src, n, "wrong")
		if _, err := ensureBundle(src, local); err == nil {
			t.Fatal("accepted substituted", n)
		}
		if err := os.Remove(filepath.Join(src, n)); err != nil {
			t.Fatal(err)
		}
		if _, err := ensureBundle(src, local); err == nil {
			t.Fatal("accepted missing", n)
		}
		put(src, n, n)
	}
	dir, err := ensureBundle(src, local)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ensureBundle(src, local); err != nil {
		t.Fatal(err)
	}
	put(dir, audioFiles[2], "wrong")
	if _, err = ensureBundle(src, local); err == nil {
		t.Fatal("ignored changed destination")
	}
	if entries, err := os.ReadDir(filepath.Dir(dir)); err != nil || len(entries) != 1 {
		t.Fatal("partial install retained")
	}
}
func TestAPORefusesLinks(t *testing.T) {
	name := filepath.Join(t.TempDir(), "alias")
	if os.Symlink("install.go", name) != nil {
		t.Skip("no symlinks")
	}
	if _, err := bundle.Hash(name); err == nil {
		t.Fatal("accepted linked asset")
	}
}
