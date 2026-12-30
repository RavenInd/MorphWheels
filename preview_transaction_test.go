package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

func stagedPreview(t *testing.T, mode updateLaunch, watch bool) (string, string, *previewTxn) {
	t.Helper()
	old, src := t.TempDir(), t.TempDir()
	for _, name := range assets {
		for dir, value := range map[string]string{old: "before ", src: "after "} {
			if name == assets[1] {
				value = "unchanged "
			}
			if err := os.WriteFile(filepath.Join(dir, name), []byte(value+name), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	dest, err := installBundle(old, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pack.gdpack", "Uninstall.exe"} {
		if err = os.WriteFile(filepath.Join(dest, name), []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	previous, err := previewDigest(dest)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := beginPreview(src, dest, previous, mode, watch)
	if err != nil {
		t.Fatal(err)
	}
	return src, dest, tx
}

func TestPreviewCrashRecovery(t *testing.T) {
	if raw := os.Getenv("MW_PREVIEW_TEST_STOP"); raw != "" {
		step, err := strconv.Atoi(raw)
		if err != nil {
			t.Fatal(err)
		}
		src, dest := os.Getenv("MW_PREVIEW_TEST_SRC"), os.Getenv("MW_PREVIEW_TEST_DEST")
		tx, err := loadPreview(src, dest)
		if err != nil || tx == nil {
			t.Fatal(err)
		}
		if step == 0 {
			os.Exit(77)
		}
		err = tx.publish(src, dest, func(a, b string) error {
			if e := os.Rename(a, b); e != nil {
				return e
			}
			step--
			if step == 0 {
				os.Exit(77)
			}
			return nil
		})
		t.Fatal("missed crash point", err)
	}
	for n := 0; n <= 2*len(assets); n++ {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			mode := []updateLaunch{updateClosed, updateWindow, updateTray}[n%3]
			src, dest, want := stagedPreview(t, mode, n%2 == 0)
			cmd := exec.Command(os.Args[0], "-test.run", "^TestPreviewCrashRecovery$")
			cmd.Env = append(os.Environ(), "MW_PREVIEW_TEST_STOP="+strconv.Itoa(n), "MW_PREVIEW_TEST_SRC="+src, "MW_PREVIEW_TEST_DEST="+dest)
			if err := cmd.Run(); err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 77 {
				t.Fatal("crash failed", err)
			}
			tx, err := loadPreview(src, dest)
			if err != nil || tx == nil || *tx != *want {
				t.Fatal("lost journal", tx, err)
			}
			if step, err := tx.progress(src, dest); err != nil || step != n {
				t.Fatal(step, err)
			}
			if _, err := planUpdate(src, dest); err == nil {
				t.Fatal("trusted unshipped source based on manifest")
			}
			if err := tx.publish(src, dest, os.Rename); err != nil {
				t.Fatal(err)
			}
			// Files published but Windows registration interrupted. Another
			// prepare must not move any more files or discard the launch mode.
			tx, err = loadPreview(src, dest)
			if err != nil || tx == nil || *tx != *want {
				t.Fatal("lost state before registration", err)
			}
			if err = tx.publish(src, dest, func(a, b string) error { t.Fatal("unexpected second move"); return nil }); err != nil {
				t.Fatal(err)
			}
			if err = tx.finish(src, dest, false); err != nil {
				t.Fatal(err)
			}
			if got, e := previewDigest(dest); e != nil || got != want.After {
				t.Fatal("mixed bundle", e)
			}
			if left, e := loadPreview(src, dest); e != nil || left != nil {
				t.Fatal("journal retained")
			}
			for _, name := range []string{"pack.gdpack", "Uninstall.exe"} {
				if b, e := os.ReadFile(filepath.Join(dest, name)); e != nil || string(b) != "keep" {
					t.Fatal("user data changed", name)
				}
			}
		})
	}
}

func TestPreviewInterruptedRollback(t *testing.T) {
	src, dest, tx := stagedPreview(t, updateWindow, true)
	n := 0
	disk := errors.New("disk unavailable")
	err := tx.publish(src, dest, func(a, b string) error {
		n++
		if n == 9 || n == 12 {
			return disk
		}
		return os.Rename(a, b)
	})
	if !errors.Is(err, disk) {
		t.Fatal(err)
	}
	tx, err = loadPreview(src, dest)
	if err != nil || tx == nil {
		t.Fatal("missing recovery", err)
	}
	if n, e := tx.progress(src, dest); n != 6 || e != nil {
		t.Fatal(n, e)
	}
	if tx.finish(src, dest, false) == nil || tx.finish(src, dest, true) == nil {
		t.Fatal("discarded partial backup")
	}
	if err = tx.publish(src, dest, os.Rename); err != nil {
		t.Fatal(err)
	}
	if err = tx.finish(src, dest, false); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewRejectModifiedState(t *testing.T) {
	for _, part := range []string{"journal", "backup", "incoming", "installed", "source", "out-of-order", "link"} {
		t.Run(part, func(t *testing.T) {
			src, dest, tx := stagedPreview(t, updateTray, false)
			moves := previewMoves(dest)
			for _, m := range moves[:2] {
				if err := os.Rename(m.from, m.to); err != nil {
					t.Fatal(err)
				}
			}
			path := map[string]string{"journal": filepath.Join(previewStage(dest), previewManifest), "backup": moves[0].to, "incoming": moves[3].from, "installed": moves[1].to, "source": filepath.Join(src, assets[0])}[part]
			switch part {
			case "out-of-order":
				if err := os.Rename(moves[4].from, moves[4].to); err != nil {
					t.Fatal(err)
				}
			case "link":
				if err := os.Remove(moves[1].to); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(src, assets[0]), moves[1].to); err != nil {
					t.Skip(err)
				}
			default:
				if err := os.WriteFile(path, []byte("modified"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := loadPreview(src, dest); err == nil {
				t.Fatal("accepted modified state")
			}
			if err := tx.publish(src, dest, func(a, b string) error { t.Fatal("moved file"); return nil }); err == nil {
				t.Fatal("unverified write")
			}
		})
	}
}
