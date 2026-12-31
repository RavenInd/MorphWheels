package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestHistory(t *testing.T) {
	seen := map[string]bool{}
	for n := 11; n < Current; n++ {
		digest := Previous(n)
		raw, err := hex.DecodeString(digest)
		if err != nil || len(raw) != 32 || seen[digest] || !Known(digest) || LegacyShutdown(digest) != (n <= 12) {
			t.Fatal(n)
		}
		seen[digest] = true
	}
	if Known("") || Known("other") || Known(Previous(Current)) || Previous(10) != "" {
		t.Fatal("unknown preview")
	}
	if Previous(24) != "c8d184984c45ab0a1350e67ffe679b36f5a8112b304956470f9e958045f773f8" {
		t.Fatal("shipped D24")
	}
	if Previous(25) != "bc7fff8cf3c445e1da9c36f68020feb7ba3a6dbf350e307f006ee520edb3d2a7" {
		t.Fatal("shipped D25")
	}
	if Previous(26) != "53ae75f11b978cf0b2d16a3756899f72c9393808f416755a3f59789c19004ccb" {
		t.Fatal("shipped RC1")
	}
	if Previous(27) != "dc2ccfee5f6989898d741b523d4919ea516b47eb0b81ef6b1e2a16c3643667a2" {
		t.Fatal("shipped Build 27")
	}
	if Previous(28) != "c8f0363d0a355308db2119fdbe7afb06dea12baa9070fc0b808bbb4563af77e3" {
		t.Fatal("shipped Build 28")
	}
	if Previous(34) != "02b8d04ca2d308dbe172f63e1915c61be241d70cce815c59bb3076b58d3e7d5e" {
		t.Fatal("shipped Build 34")
	}
	if Previous(33) != "42a9b0d9c7b10d52ee7bd8b54c15d1744bd02f7b77545f9a83d9a41b396a3261" {
		t.Fatal("shipped Build 33")
	}
	if Previous(32) != "e80c32815c5dc849ff4c0d12975313c3aa901c0bc326c1c56d85fc71402f51b0" {
		t.Fatal("shipped Build 32")
	}
	if Previous(31) != "900afb6e47e8807a154c52333a9dd90e1c5758a9e79cea6de1224ba1af53084d" {
		t.Fatal("shipped Build 31")
	}
	if Previous(30) != "923f443f3a139fd7ebb8ded5447785c80f3129d2faf613b1da5b4febaeb75bb4" {
		t.Fatal("shipped Build 30")
	}
	if Previous(29) != "896e669a161a36de5b6cc5145a27b580f12693961a7226268ff990a89ee084ba" {
		t.Fatal("shipped Build 29")
	}
}
func TestDigest(t *testing.T) {
	root := t.TempDir()
	path := func(name string) string { return filepath.Join(root, name) }
	list := Files()
	list[0] = "other"
	expected := sha256.New()
	for i, name := range Files() {
		if name == "other" {
			t.Fatal("manifest mutated")
		}
		if d, n, _, err := Scan(path); err != nil || n != i || d != "" {
			t.Fatal(d, n, err)
		}
		if _, err := Digest(path); !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.WriteFile(path(name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		hash := sha256.Sum256([]byte(name))
		expected.Write(hash[:])
	}
	if d, err := Digest(path); err != nil || d != hex.EncodeToString(expected.Sum(nil)) {
		t.Fatal(d, err)
	}
	name := Files()[0]
	if err := os.Truncate(path(name), 0); err != nil {
		t.Fatal(err)
	}
	if d, _, f, e := Scan(path); e == nil || d != "" || f != name {
		t.Fatal(d, f, e)
	}
}
