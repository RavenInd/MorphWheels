package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Install only bundle assets, never nearby user files or another version.
var assets = []string{"MorphWheels.exe", "MorphWheelsClient.exe", "MorphSession.exe", "MorphAudioSend.exe", "MorphAudioCapture.dll", "README.md", "THIRD_PARTY_NOTICES.txt"}

// Only the release builder passes this pin via the Go linker. A diagnostic
// DLL on its own is never a driver package. No user-editable trust switch.
var audioPackagePin string
var audioFiles = []string{"MorphAudioCapture.dll", "MorphAudioCapture.inf", "MorphAudioCapture.cat", "MorphAudioExtension.inf", "MorphAudioExtension.cat"}

func bundleAssets() []string {
	if audioPackagePin == "" {
		return assets
	}
	return append(append([]string{}, assets...), audioFiles[1:]...)
}

// Hash a bounded stream. Do not follow symlinks or accept a changed file.
func bundleHash(path string) ([32]byte, error) {
	var result [32]byte
	st, e := os.Lstat(path)
	if e != nil {
		return result, e
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 32<<20 {
		return result, fmt.Errorf("invalid bundle file: %s", filepath.Base(path))
	}
	f, e := os.Open(path)
	if e != nil {
		return result, e
	}
	defer f.Close()
	return hashOpenAsset(f, st)
}

// Hash the open handle itself. Windows also uses this while holding the
// launch guard, so validation and process creation refer to the same file.
func hashOpenAsset(f *os.File, st os.FileInfo) ([32]byte, error) {
	var result [32]byte
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 32<<20 {
		return result, fmt.Errorf("invalid bundle file")
	}
	opened, e := f.Stat()
	if e != nil || !os.SameFile(st, opened) {
		return result, fmt.Errorf("bundle file changed")
	}
	hash := sha256.New()
	n, e := io.Copy(hash, io.LimitReader(f, st.Size()+1))
	if e != nil || n != st.Size() {
		return result, fmt.Errorf("bundle read failed")
	}
	copy(result[:], hash.Sum(nil))
	return result, nil
}

// Stage-MorphAudio.ps1 signs nothing. It verifies the signed release on
// Windows and supplies SHA256(concat(raw file SHA256s)) in this exact order.
func verifyAudioBundle(root string) error {
	if audioPackagePin == "" {
		for _, name := range audioFiles[1:] {
			if _, e := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(e) {
				return fmt.Errorf("unexpected APO file: %s", name)
			}
		}
		return nil
	}
	sum := sha256.New()
	for _, name := range audioFiles {
		hash, err := bundleHash(filepath.Join(root, name))
		if err != nil {
			return err
		}
		sum.Write(hash[:])
	}
	if hex.EncodeToString(sum.Sum(nil)) != audioPackagePin {
		return fmt.Errorf("MorphAudio package verification failed")
	}
	return nil
}

func installBundle(src, local string) (string, error) {
	if !filepath.IsAbs(local) {
		return "", fmt.Errorf("LOCALAPPDATA unavailable")
	}
	base := filepath.Join(local, "MorphWheels")
	if e := os.MkdirAll(base, 0700); e != nil {
		return "", e
	}
	dest := filepath.Join(base, version)
	if _, e := os.Lstat(dest); e == nil {
		return "", fmt.Errorf("Версия уже установлена. Открой MorphWheels в меню «Пуск».")
	} else if !os.IsNotExist(e) {
		return "", e
	}
	stage, e := os.MkdirTemp(base, ".setup-")
	if e != nil {
		return "", e
	}
	defer os.RemoveAll(stage)
	if e := verifyAudioBundle(src); e != nil {
		return "", e
	}
	files := bundleAssets()
	for _, f := range files {
		if e := copyAsset(filepath.Join(src, f), filepath.Join(stage, f)); e != nil {
			return "", e
		}
	}
	if e := verifyAudioBundle(stage); e != nil {
		return "", e
	}
	if e := os.Rename(stage, dest); e != nil {
		return "", e
	}
	return dest, nil
}
func copyAsset(src, dst string) error {
	st, e := os.Lstat(src)
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > 32<<20 {
		return fmt.Errorf("invalid bundle file: %s", filepath.Base(src))
	}
	f, e := os.Open(src)
	if e != nil {
		return e
	}
	defer f.Close()
	if e = os.MkdirAll(filepath.Dir(dst), 0700); e != nil {
		return e
	}
	to, e := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, st.Mode().Perm())
	if e != nil {
		return e
	}
	_, e = io.CopyN(to, f, st.Size())
	if e == nil {
		e = to.Sync()
	}
	if closeErr := to.Close(); e == nil {
		e = closeErr
	}
	return e
}

// Only fixed, positional switches from the wizard are accepted. Neither
// installation paths nor command names come from command-line arguments.
type setupChoices struct{ startup, steam bool }

func parseChoices(flags string) (setupChoices, error) {
	if len(flags) != 2 {
		return setupChoices{}, fmt.Errorf("Открой мастер установки MorphWheels")
	}
	for _, v := range flags {
		if v != '0' && v != '1' {
			return setupChoices{}, fmt.Errorf("Неверный параметр установки")
		}
	}
	return setupChoices{flags[0] == '1', flags[1] == '1'}, nil
}

func wizardOptions(flags string) (desktop, mic, force bool, choices setupChoices, err error) {
	flags, desktop = strings.CutPrefix(flags, "desk")
	flags, mic = strings.CutPrefix(flags, "mic")
	if mic {
		flags, force = strings.CutPrefix(flags, "force")
	}
	choices, err = parseChoices(flags)
	return
}

// Only restore absent files from the same build. An interrupted uninstaller
// can leave a subset of assets, or just an unrelated pack in the directory.
// Inspect the entire set before publishing anything or asking a client to exit.
func inspectBundle(src, dest string) (missing []string, launcher bool, err error) {
	mismatch := fmt.Errorf("Папка %s содержит другие файлы этой версии. Повтори установку той же сборкой или заверши удаление через параметры Windows.", dest)
	if info, e := os.Lstat(dest); e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, false, mismatch
	}
	for _, dir := range []string{src, dest} {
		if e := verifyAudioBundle(dir); e != nil {
			return nil, false, e
		}
	}
	for _, name := range bundleAssets() {
		x, e := bundleHash(filepath.Join(src, name))
		if e != nil {
			return nil, false, e
		}
		y, e := bundleHash(filepath.Join(dest, name))
		if os.IsNotExist(e) && audioPackagePin == "" {
			missing = append(missing, name)
			continue
		}
		if e != nil || x != y {
			return nil, false, mismatch
		}
		if name == "MorphWheels.exe" {
			launcher = true
		}
	}
	if info, e := os.Lstat(filepath.Join(dest, "Uninstall.exe")); e == nil {
		if !launcher || !info.Mode().IsRegular() {
			return nil, false, mismatch
		}
	} else if !os.IsNotExist(e) {
		return nil, false, e
	}
	return missing, launcher, nil
}

// Stage all missing assets first. Link is atomic and refuses to replace
// a path created after inspection. Publish the launcher last. On any
// interruption the next run can validate the subset and continue.
func restoreMissing(src, dest string, missing []string) error {
	stage, err := os.MkdirTemp(filepath.Dir(dest), ".repair-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, name := range missing {
		from, to := filepath.Join(src, name), filepath.Join(stage, name)
		if err = copyAsset(from, to); err != nil {
			return err
		}
		x, e := bundleHash(from)
		if e != nil {
			return e
		}
		if y, e := bundleHash(to); e != nil || x != y {
			return fmt.Errorf("Не удалось проверить файл %s", name)
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		name := missing[i]
		if err = os.Link(filepath.Join(stage, name), filepath.Join(dest, name)); err != nil {
			return err
		}
	}
	return nil
}

func ensureBundle(src, local string) (string, error) {
	if !filepath.IsAbs(local) {
		return "", fmt.Errorf("LOCALAPPDATA unavailable")
	}
	dest := filepath.Join(local, "MorphWheels", version)
	if _, err := os.Lstat(dest); os.IsNotExist(err) {
		return installBundle(src, local)
	} else if err != nil {
		return "", err
	}
	missing, _, err := inspectBundle(src, dest)
	if err != nil {
		return "", err
	}
	if len(missing) > 0 {
		if err = restoreMissing(src, dest, missing); err != nil {
			return "", err
		}
		if left, _, err := inspectBundle(src, dest); err != nil {
			return "", err
		} else if len(left) > 0 {
			return "", fmt.Errorf("Не удалось восстановить файлы MorphWheels")
		}
	}
	return dest, nil
}

var installVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// The application lives directly under its own versioned directory.
func ownShortcut(target, args, existing, existingArgs string) bool {
	if existingArgs != args || !filepath.IsAbs(existing) || filepath.Clean(existing) != existing {
		return false
	}
	versionDir := filepath.Dir(existing)
	return strings.EqualFold(filepath.Base(existing), "MorphWheels.exe") &&
		installVersion.MatchString(filepath.Base(versionDir)) &&
		strings.EqualFold(filepath.Dir(versionDir), filepath.Dir(filepath.Dir(target)))
}

// An upgrade can redirect a shortcut from an older release. An uninstall
// must not delete a link pointing at a different installed version.
func removableShortcut(target, args, existing, existingArgs string) bool {
	return strings.EqualFold(target, existing) && ownShortcut(target, args, existing, existingArgs)
}
