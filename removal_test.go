package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"example.com/gachiduo/internal/bundle"
)

func TestRemovalWait(t *testing.T) {
	states := []bool{false, true, false, true, true}
	if err := waitForExit(func() bool {
		v := states[0]
		states = states[1:]
		return v
	}, time.Second, 0); err != nil || len(states) != 0 {
		t.Fatal(err, states)
	}
	if waitForExit(func() bool { return false }, 0, 0) == nil {
		t.Fatal("failed wait permitted deletion")
	}
}

func TestWizardMicOptions(t *testing.T) {
	for _, v := range []struct {
		flags                               string
		desktop, mic, force, startup, steam bool
	}{
		{"desk01", true, false, false, false, true}, {"mic11", false, true, false, true, true},
		{"deskmicforce10", true, true, true, true, false}, {"micforce00", false, true, true, false, false},
	} {
		d, m, f, c, err := wizardOptions(v.flags)
		if err != nil || d != v.desktop || m != v.mic || f != v.force || c.startup != v.startup || c.steam != v.steam {
			t.Fatal(v.flags, d, m, f, c, err)
		}
	}
	for _, flags := range []string{"force11", "deskforce01", "micforceforce10", "micforce", "desk11mic"} {
		if _, _, _, _, err := wizardOptions(flags); err == nil {
			t.Fatal(flags)
		}
	}
}

func TestPreviewReplacement(t *testing.T) {
	src, old := t.TempDir(), t.TempDir()
	for _, name := range assets {
		for root, content := range map[string]string{src: "new", old: "old"} {
			if err := os.WriteFile(filepath.Join(root, name), []byte(content+" "+name), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if previousPreview(old) != "" {
		t.Fatal("accepted arbitrary old package")
	}
	for fault := 0; fault <= len(assets)*2; fault++ {
		dest, err := installBundle(old, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		extra := filepath.Join(dest, "Uninstall.exe")
		if err = os.WriteFile(extra, []byte("old uninstaller"), 0600); err != nil {
			t.Fatal(err)
		}
		digest, err := previewDigest(dest)
		if err != nil {
			t.Fatal(err)
		}
		if replacePreview(src, dest, "changed", os.Rename) == nil {
			t.Fatal("accepted modified package")
		}
		calls := 0
		err = replacePreview(src, dest, digest, func(a, b string) error {
			calls++
			if calls == fault {
				return errors.New("locked")
			}
			return os.Rename(a, b)
		})
		want := old
		if fault == 0 {
			want = src
		}
		if (err == nil) != (fault == 0) {
			t.Fatal(fault, err)
		}
		h, _ := previewDigest(want)
		if got, e := previewDigest(dest); got != h || e != nil {
			t.Fatal(fault, got, e)
		}
		if content, e := os.ReadFile(extra); e != nil || string(content) != "old uninstaller" {
			t.Fatal("uninstaller changed", e)
		}
		dirs, e := os.ReadDir(filepath.Dir(dest))
		if e != nil || len(dirs) != 1 {
			t.Fatal("stage left behind", dirs)
		}
	}
}

func TestRemovalUsesTrayExit(t *testing.T) {
	done := make(chan struct{})
	s := &Studio{exit: func() { close(done) }}
	s.exitForRemoval(0, true, false)
	s.exitForRemoval(0, false, true)
	s.exitForRemoval(41, true, true)
	s.configuring.Store(true)
	s.exitForRemoval(0, true, true)
	if s.leaving() || s.stopping.Load() {
		t.Fatal("premature shutdown")
	}
	s.configuring.Store(false)
	s.exitForRemoval(0, true, true)
	s.exitForRemoval(0, true, true)
	if !s.stopping.Load() || s.exitMode.Load() != exitClosing {
		t.Fatal("studio did not stop")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("exit not called")
	}
}

// Run the same three phases as the wizard for an isolated file fixture.
// Production additionally keeps the backup until registration succeeds.
func replacePreview(src, dest, expected string, rename func(string, string) error) error {
	tx, err := beginPreview(src, dest, expected, updateClosed, false)
	if err != nil {
		return err
	}
	if err = tx.publish(src, dest, rename); err != nil {
		return errors.Join(err, tx.finish(src, dest, true))
	}
	return tx.finish(src, dest, false)
}

func previousPreview(dir string) string {
	if audioPackagePin != "" || version != "0.22.0" {
		return ""
	}
	digest, err := previewDigest(dir)
	if err != nil {
		return ""
	}
	if bundle.Known(digest) {
		return digest
	}
	return ""
}
