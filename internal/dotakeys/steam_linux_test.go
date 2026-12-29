package dotakeys

import (
	"os"
	"path/filepath"
	"testing"
)

func TestActiveLoginUser(t *testing.T) {
	writeLogin := func(dir, body string) {
		p := filepath.Join(dir, "config", "loginusers.vdf")
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
	}
	makeKeys := func(root, user string) string {
		p := filepath.Join(root, "userdata", user, "570", "remote", "cfg", FileName)
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(profile), 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}

	root := t.TempDir()
	link := filepath.Join(t.TempDir(), "steam-link")
	if e := os.Symlink(root, link); e != nil {
		t.Fatal(e)
	}
	p1 := makeKeys(root, "757488329")
	_ = makeKeys(root, "86870856")

	// Modern Steam Linux: AutoLogin "1" without MostRecent, with symlinked roots.
	writeLogin(root, `"users"
{
	"76561198717754057"
	{
		"AccountName"		"first"
		"AutoLogin"		"1"
		"Timestamp"		"1798545027"
	}
	"76561198047136584"
	{
		"AccountName"		"second"
		"AutoLogin"		"0"
		"Timestamp"		"1798494535"
	}
}`)
	roots := []string{link, root}
	got := activeLoginUser(roots)
	if got != "757488329" {
		t.Fatalf("got %q, want 757488329", got)
	}
	file, e := locate(roots, got)
	if e != nil {
		t.Fatalf("locate err: %v", e)
	}
	fi1, _ := os.Stat(file)
	fi2, _ := os.Stat(p1)
	if !os.SameFile(fi1, fi2) {
		t.Fatalf("locate got %q, want same file as %q", file, p1)
	}

	// MostRecent takes precedence over AutoLogin.
	writeLogin(root, `"users"
{
	"76561198717754057" { "AutoLogin" "1" "MostRecent" "0" }
	"76561198047136584" { "AutoLogin" "0" "MostRecent" "1" }
}`)
	if got := activeLoginUser(roots); got != "86870856" {
		t.Fatalf("got %q, want 86870856", got)
	}

	// Ambiguous multiple MostRecent / AutoLogin fails closed.
	writeLogin(root, `"users"
{
	"76561198717754057" { "AutoLogin" "1" }
	"76561198047136584" { "AutoLogin" "1" }
}`)
	if got := activeLoginUser(roots); got != "" {
		t.Fatalf("expected empty on tie, got %q", got)
	}

	// Malformed file fails closed.
	writeLogin(root, `"users" { "unterminated`)
	if got := activeLoginUser(roots); got != "" {
		t.Fatalf("expected empty on malformed VDF, got %q", got)
	}
}
