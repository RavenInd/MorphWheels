package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupFixture(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	for _, name := range assets {
		if err := os.WriteFile(filepath.Join(src, name), []byte("shipped "+name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return src
}

// Mirror the order following a successful Windows cleanup. Exercise the
// file backend with every possible interruption before the launcher goes.
func checkReinstall(t *testing.T, src string) {
	t.Helper()
	order := []string{"MorphSession.exe", "MorphAudioSend.exe", "MorphAudioCapture.dll", "README.md", "THIRD_PARTY_NOTICES.txt", "MorphWheelsClient.exe", "MorphWheels.exe"}
	for n := 0; n <= len(order); n++ {
		t.Run(fmt.Sprintf("removed-%d", n), func(t *testing.T) {
			local := t.TempDir()
			dest, err := installBundle(src, local)
			if err != nil {
				t.Fatal(err)
			}
			pack := filepath.Join(dest, "мои колёса.gdpack")
			if err := os.WriteFile(pack, []byte("personal"), 0600); err != nil {
				t.Fatal(err)
			}
			for _, file := range order[:n] {
				if err := os.Remove(filepath.Join(dest, file)); err != nil {
					t.Fatal(err)
				}
			}
			plan, err := planUpdate(src, dest)
			if err != nil {
				t.Fatal("cannot reinstall", err)
			}
			if plan.installed != (n < len(order)) || plan.replace != "" || plan.pending != nil {
				t.Fatal("wrong plan", plan)
			}
			if _, err := ensureBundle(src, local); err != nil {
				t.Fatal("restore missing files", err)
			}
			hash, _ := previewDigest(src)
			if got, err := previewDigest(dest); err != nil || got != hash {
				t.Fatal("incomplete reinstall", got, err)
			}
			if b, err := os.ReadFile(pack); err != nil || string(b) != "personal" {
				t.Fatal("lost user pack")
			}
		})
	}
}

func TestSetupReinstall(t *testing.T) {
	checkReinstall(t, setupFixture(t))
}

func TestSetupRepairRefusesChanges(t *testing.T) {
	for _, kind := range []string{"changed", "unrelated", "link", "audio", "missing-source", "uninstaller-link"} {
		t.Run(kind, func(t *testing.T) {
			src := setupFixture(t)
			local := t.TempDir()
			dest, err := installBundle(src, local)
			if err != nil {
				t.Fatal(err)
			}
			missing := filepath.Join(dest, assets[2])
			if err := os.Remove(missing); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dest, assets[3])
			switch kind {
			case "changed":
				err = os.WriteFile(target, []byte("edited"), 0600)
			case "link":
				if err = os.Remove(target); err == nil {
					err = os.Symlink(filepath.Join(src, assets[3]), target)
				}
			case "audio":
				err = os.WriteFile(filepath.Join(dest, audioFiles[1]), []byte("foreign"), 0600)
			case "missing-source":
				err = os.Remove(filepath.Join(src, assets[2]))
			case "unrelated":
				if err = os.Remove(filepath.Join(dest, assets[0])); err == nil {
					err = os.WriteFile(filepath.Join(dest, "Uninstall.exe"), []byte("foreign"), 0600)
				}
			case "uninstaller-link":
				err = os.Symlink(target, filepath.Join(dest, "Uninstall.exe"))
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := planUpdate(src, dest); err == nil {
				t.Fatal("accepted unsafe plan")
			}
			if _, err := ensureBundle(src, local); err == nil {
				t.Fatal("repaired unknown files")
			}
			if _, err := os.Lstat(missing); !os.IsNotExist(err) {
				t.Fatal("partial write before validation")
			}
		})
	}
}

// Inject one failed publish and then a second error at each possible
// reverse move. A retry must recover the exact move prefix and launch state.
func TestSetupAllRollbackInterruptions(t *testing.T) {
	faults := 0
	for fail := 1; fail <= len(assets)*2; fail++ {
		for undo := 1; undo < fail; undo++ {
			src, dest, tx := stagedPreview(t, updateTray, true)
			called := 0
			err := tx.publish(src, dest, func(a, b string) error {
				called++
				if called == fail || called == fail+undo {
					return os.ErrPermission
				}
				return os.Rename(a, b)
			})
			if !errors.Is(err, os.ErrPermission) || called != fail+undo {
				t.Fatal(fail, undo, called, err)
			}
			resumed, err := loadPreview(src, dest)
			if err != nil || resumed == nil || *resumed != *tx {
				t.Fatal(fail, undo, "lost journal", err)
			}
			if step, err := resumed.progress(src, dest); err != nil || step != fail-undo {
				t.Fatal(fail, undo, step, err)
			}
			if err := resumed.publish(src, dest, os.Rename); err != nil {
				t.Fatal(fail, undo, err)
			}
			if err := resumed.finish(src, dest, false); err != nil {
				t.Fatal(fail, undo, err)
			}
			if got, err := previewDigest(dest); err != nil || got != tx.After {
				t.Fatal("mixed payload", got, err)
			}
			if data, err := os.ReadFile(filepath.Join(dest, "pack.gdpack")); err != nil || string(data) != "keep" {
				t.Fatal("changed user data")
			}
			faults++
		}
	}
	t.Logf("%d interrupted rollbacks recovered", faults)
}

func TestSetupRemovalOrder(t *testing.T) {
	raw, err := os.ReadFile("installer/setup.nsi")
	if err != nil {
		t.Fatal(err)
	}
	_, script, ok := strings.Cut(string(raw), `Section "Uninstall"`)
	if !ok {
		t.Fatal("no uninstaller")
	}
	for _, s := range []string{
		`IfFileExists "$INSTDIR\MorphWheels.exe" cleanup`,
		`"InstallLocation"`,
		`StrCmp $1 $INSTDIR 0 blocked`,
		`"RemovalReady"`,
		`StrCmp $1 1 removeWizard blocked`,
		`-uninstall`,
		`StrCmp $0 0 remove`,
		`Delete "$INSTDIR\MorphSession.exe"`,
		`IfErrors busyApp`,
		`"RemovalReady" 1`,
		`Delete "$INSTDIR\MorphWheels.exe"`,
		`IfErrors busyApp`,
		`removeWizard:`,
		`Delete "$INSTDIR\Uninstall.exe"`,
		`IfErrors busyApp`,
		`DeleteRegKey HKCU "${ARP}"`,
		`IfErrors`,
	} {
		_, script, ok = strings.Cut(script, s)
		if !ok {
			t.Fatal("missing or out of order", s)
		}
	}
}

func TestSetupShortcutOwnership(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, version, "MorphWheels.exe")
	other := filepath.Join(dir, "0.21.1", "MorphWheels.exe")
	if !ownShortcut(current, "", other, "") || removableShortcut(current, "", other, "") {
		t.Fatal("cross-version shortcut handling")
	}
	if !removableShortcut(current, "-play-dota", current, "-play-dota") || removableShortcut(current, "", current, "-custom") {
		t.Fatal("shortcut arguments")
	}
}
