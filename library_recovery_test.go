package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"example.com/gachiduo/internal/audio"
)

func reviewLibrary(t *testing.T, file, name string) []byte {
	t.Helper()
	l := studioFixture(t).current.Load().lib
	l.Active = 1
	l.Packs[1] = Profile{Name: name, Wheels: []Ring{{Name: "Мой голос", Kind: "sound", Key: "F6", Enabled: true, Items: []Entry{{Label: "Мой клип", Gain: 73, Sound: audio.Wave([]byte{1, 0, 2, 0})}}}}}
	if err := persistLibrary(file, l, false); err != nil {
		t.Fatal(err)
	}
	return generationBytes(t, file)
}
func generationBytes(t *testing.T, file string) []byte {
	t.Helper()
	b, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func checkPersonalClip(t *testing.T, file, name string) {
	t.Helper()
	v := loadTestLibrary(t, file).lib
	p := v.Packs[v.Active]
	if p.Name != name || len(p.Wheels) != 1 || p.Wheels[0].Key != "F6" || p.Wheels[0].Items[0].Gain != 73 || !bytes.Equal(p.Wheels[0].Items[0].Sound, audio.Wave([]byte{1, 0, 2, 0})) {
		t.Fatalf("%s lost profile, audio or controls. Active %q", file, p.Name)
	}
}
func TestBackupOnlyAcrossTwoSaves(t *testing.T) {
	for _, mode := range []string{"launch", "setup", "autostart", "damaged"} {
		t.Run(mode, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "library.json")
			before := reviewLibrary(t, f+".bak", "Мой")
			switch mode {
			case "autostart":
				l := loadTestLibrary(t, f).lib
				l.Options.Autostart = true
				if err := persistLibrary(f, l, false); err != nil {
					t.Fatal(err)
				}
			case "setup":
				cycleLibrary(t, f, false)
			case "damaged":
				if e := os.WriteFile(f, []byte("{broken"), 0600); e != nil {
					t.Fatal(e)
				}
			}
			live, restored, e := startLibrary(f)
			if e != nil || restored != (mode == "launch" || mode == "damaged") {
				t.Fatal(mode, e, restored)
			}
			if restored && !bytes.Equal(generationBytes(t, f+".bak"), before) {
				t.Fatal("rotated sole copy")
			}
			if mode == "damaged" {
				names, _ := filepath.Glob(f + ".damaged-*")
				if len(names) != 1 || string(generationBytes(t, names[0])) != "{broken" {
					t.Fatal("original not retained")
				}
			}
			if live.lib.StockVersion != stockVersion {
				cycleLibrary(t, f, false)
			}
			for range 2 {
				l := loadTestLibrary(t, f).lib
				l.Options.Volume--
				l.Revision++
				if err := saveLibrary(f, l); err != nil {
					t.Fatal(err)
				}
				checkPersonalClip(t, f, "Мой")
				checkPersonalClip(t, f+".bak", "Мой")
			}
			if _, again, err := startLibrary(f); err != nil || again {
				t.Fatal("failed restart", err)
			}
		})
	}
}
func TestNoDefaultOverInvalidBackup(t *testing.T) {
	f := filepath.Join(t.TempDir(), "library.json")
	if _, recovered, e := startLibrary(f); e != nil || recovered {
		t.Fatal(e)
	}
	if err := os.WriteFile(f+".bak", []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := startLibrary(f); err == nil {
		t.Fatal("bad backup accepted")
	}
	if _, err := loadLibrary(f); err == nil {
		t.Fatal("setup initialized defaults over only backup")
	}
	if err := serviceLibrary(f, false); err == nil {
		t.Fatal("setup accepted corrupt data")
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) || string(generationBytes(t, f+".bak")) != "{}" {
		t.Fatal("changed files")
	}
}
func TestLibraryCommitAndRetry(t *testing.T) {
	for _, mode := range []string{"fail-first", "fail-second", "fail-second-no-bak", "interrupted", "changed"} {
		t.Run(mode, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "library.json")
			a := reviewLibrary(t, f, "current")
			var b []byte
			if mode != "fail-second-no-bak" {
				b = reviewLibrary(t, f+".bak", "independent")
			}
			p, e := prepareLibraryChange(f, false)
			if e != nil {
				t.Fatal(e)
			}
			defer p.close()
			if mode == "interrupted" {
				if err := os.Rename(p.backup.tmp, p.backup.path); err != nil {
					t.Fatal(err)
				}
			} else {
				if mode == "changed" {
					b = reviewLibrary(t, f+".bak", "independent")
				}
				count := 0
				err := p.publish(func(src, dst string) error {
					count++
					if (mode == "fail-first" && count == 1) || count == 2 {
						return os.ErrPermission
					}
					return os.Rename(src, dst)
				})
				if mode == "changed" && (!errors.Is(err, errRevision) || count != 0) {
					t.Fatal("lost concurrent update")
				}
				if err == nil {
					t.Fatal("false success")
				}
				if b == nil {
					if _, err = os.Stat(f + ".bak"); !os.IsNotExist(err) {
						t.Fatal("new backup left behind")
					}
				} else if !bytes.Equal(b, generationBytes(t, f+".bak")) {
					t.Fatal("backup changed")
				}
			}
			if !bytes.Equal(a, generationBytes(t, f)) {
				t.Fatal("primary published too early")
			}
			p.close()
			cycleLibrary(t, f, false)
			cycleLibrary(t, f, false)
			checkPersonalClip(t, f, "current")
			if b != nil {
				checkPersonalClip(t, f+".bak", "independent")
			} else {
				checkPersonalClip(t, f+".bak", "current")
			}
			if files, _ := filepath.Glob(filepath.Join(filepath.Dir(f), ".gd-*")); len(files) != 0 {
				t.Fatal("stale files", files)
			}
		})
	}
}
func TestLibraryBlocksRetirement(t *testing.T) {
	f := filepath.Join(t.TempDir(), "library.json")
	a := reviewLibrary(t, f, "primary")
	if err := os.Mkdir(f+".bak", 0700); err != nil {
		t.Fatal(err)
	}
	called := false
	retire := func() error { called = true; return nil }
	if err := finalizeUpdate(f, retire); err == nil || called || !bytes.Equal(a, generationBytes(t, f)) {
		t.Fatal("retired or changed on failure")
	}
	if err := os.Remove(f + ".bak"); err != nil {
		t.Fatal(err)
	}
	if err := finalizeUpdate(f, retire); err != nil || !called {
		t.Fatal("retry failed", err)
	}
	checkPersonalClip(t, f, "primary")
}
func TestRemovalLibraryConsent(t *testing.T) {
	for _, broken := range []string{"", ".bak"} {
		f := filepath.Join(t.TempDir(), "library.json")
		reviewLibrary(t, f, "primary")
		reviewLibrary(t, f+".bak", "secondary")
		if err := os.WriteFile(f+broken, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		a, b := generationBytes(t, f), generationBytes(t, f+".bak")
		for _, allow := range []bool{false, true} {
			prompted := false
			plan, err := removalLibrary(f, func(error) bool { prompted = true; return allow })
			if !prompted || plan != nil || (err == nil) != allow {
				t.Fatal("incorrect removal decision")
			}
			if !bytes.Equal(a, generationBytes(t, f)) || !bytes.Equal(b, generationBytes(t, f+".bak")) {
				t.Fatal("altered generations")
			}
		}
	}
}
