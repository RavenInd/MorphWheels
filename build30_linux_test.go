package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoveBeforeLinuxIntegration(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	f := filepath.Join(root, "GachiDuo", "library.json")
	b := reviewLibrary(t, f+".bak", "saved")
	if err := os.WriteFile(f, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	cleanup := func() error { calls++; return nil }
	if err := removeLinux(false, cleanup); err == nil || calls != 0 {
		t.Fatal("changed integration before consent", err)
	}
	if err := removeLinux(true, cleanup); err != nil || calls != 1 {
		t.Fatal("preserve path failed", err)
	}
	if !bytes.Equal(b, generationBytes(t, f+".bak")) || string(generationBytes(t, f)) != "{}" {
		t.Fatal("changed damaged data")
	}
	original := reviewLibrary(t, f, "current")
	if err := removeLinux(false, func() error { return os.ErrPermission }); !errors.Is(err, os.ErrPermission) || !bytes.Equal(original, generationBytes(t, f)) {
		t.Fatal("cleanup after cancelled Steam change")
	}
	if err := removeLinux(false, cleanup); err != nil {
		t.Fatal(err)
	}
	checkPersonalClip(t, f, "current")
	checkPersonalClip(t, f+".bak", "saved")
}

func TestPortalReactionKeys(t *testing.T) {
	for _, tt := range []struct {
		name                 string
		first, second, swap  bool
		key                  string
		wantSound, wantReact bool
	}{
		{"both", true, true, false, "F7", true, true},
		{"reactions only", false, true, false, "F7", false, true},
		{"voice only", true, false, false, "F7", true, false},
		{"reordered", true, true, true, "F7", true, true},
		{"remapped reactions", true, true, false, "F6", true, false},
		{"only custom", false, true, false, "F6", false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l, e := defaults()
			if e != nil {
				t.Fatal(e)
			}
			l.Active = 2
			w := l.Packs[2].Wheels
			w[1].Enabled = tt.first
			w[3].Enabled = tt.second
			w[3].Key = tt.key
			if tt.swap {
				w[1], w[3] = w[3], w[1]
			}
			s, e := compile(l)
			if e != nil {
				t.Fatal(e)
			}
			_, actions := portalBindings(s)
			if (actions["sound"] == "F11") != tt.wantSound || (actions["reactions"] == "F7") != tt.wantReact || (!tt.wantSound && actions["sound"] != "") || (!tt.wantReact && actions["reactions"] != "") {
				t.Fatal(actions)
			}
			if tt.key == "F6" && actions["ring4_0"] != "F6" {
				t.Fatal("remap lost", actions)
			}
		})
	}
}

func TestHyprlandTemporaryActions(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("requires jq")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
case "$*" in
'-j globalshortcuts') echo "$TEST_ACTIONS";;
'-j binds') echo "$TEST_BINDS";;
'keyword bind'*) echo "$*" >>"$TEST_LOG";echo ok;;
*) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "hyprctl"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "test")
	for _, tc := range []struct {
		name    string
		actions []string
		binds   string
		want    string
	}{
		{"reactions", []string{"reactions"}, "[]", "keyword bind , F7, global, mw:reactions\n"},
		{"conflict", []string{"reactions", "sound"}, `[{"keycode":73}]`, "keyword bind , F11, global, mw:sound\n"},
		{"remapped", []string{"ring4_0", "team"}, "[]", "keyword bind , F10, global, mw:team\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rows []map[string]string
			for _, id := range tc.actions {
				rows = append(rows, map[string]string{"description": "MorphWheels " + id, "name": "mw:" + id})
			}
			raw, _ := json.Marshal(rows)
			t.Setenv("TEST_ACTIONS", string(raw))
			t.Setenv("TEST_BINDS", tc.binds)
			log := filepath.Join(dir, tc.name)
			t.Setenv("TEST_LOG", log)
			out, e := exec.Command("bash", "installer/nixos/session-keys.sh", "--apply").CombinedOutput()
			if e != nil || string(generationBytes(t, log)) != tc.want {
				t.Fatal(string(out), e)
			}
		})
	}
}

// Run the actual switch block with two local packages. No Nix store, root
// privileges, desktop or sound device required.
func TestNixPackageSwitchAfterMigration(t *testing.T) {
	script := string(generationBytes(t, "installer/nixos/installer.sh.in"))
	begin := strings.LastIndex(script, "\ncheck_upgrade\n")
	end := strings.Index(script, "\ncheck \"Установлено.")
	if begin < 0 || end < begin {
		t.Fatal("missing package switch")
	}
	init := `set -eu
pin=new
state="$PWD"
current="$state/current"
link="$state/pkg-new"
app="$current/bin/morphwheels"
entry="$current/entry"
bin="$state/bin"
desktop="$state/desktop"
work="$state/work"
fail(){ exit 1; }
vacant(){ [[ ! -e $1 && ! -L $1 ]]; }
check_upgrade(){ :; }
`
	dir := t.TempDir()
	for _, pkg := range []string{"pkg-old", "pkg-new"} {
		if e := os.MkdirAll(filepath.Join(dir, pkg, "bin"), 0700); e != nil {
			t.Fatal(e)
		}
	}
	if err := os.Symlink("pkg-old", filepath.Join(dir, "current")); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(dir, "pkg-new/bin/morphwheels-setup")
	if e := os.WriteFile(helper, []byte("#!/bin/sh\n[ \"$1\" = -wizard=nix-packs ] && [ -f \"$PWD/allow\" ]\n"), 0700); e != nil {
		t.Fatal(e)
	}
	for _, ok := range []bool{false, true} {
		want := "pkg-old"
		if ok {
			want = "pkg-new"
			if e := os.WriteFile(filepath.Join(dir, "allow"), nil, 0600); e != nil {
				t.Fatal(e)
			}
		}
		c := exec.Command("bash", "-c", init+script[begin:end])
		c.Dir = dir
		out, e := c.CombinedOutput()
		got, err := os.Readlink(filepath.Join(dir, "current"))
		if err != nil || got != want || (e == nil) != ok {
			t.Fatalf("want %s got %s, %v %v, %s", want, got, e, err, out)
		}
		if _, e = os.Lstat(filepath.Join(dir, "desktop")); (e == nil) != ok {
			t.Fatal("premature shortcut", e)
		}
	}
}
