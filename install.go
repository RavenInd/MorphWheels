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

// Reopening the same setup is safe only if all released files match.
// Unknown files and previous versions are left in place.
func ensureBundle(src, local string) (string, error) {
	if !filepath.IsAbs(local) {
		return "", fmt.Errorf("LOCALAPPDATA unavailable")
	}
	dest := filepath.Join(local, "MorphWheels", version)
	info, err := os.Lstat(dest)
	if os.IsNotExist(err) {
		return installBundle(src, local)
	}
	if err != nil {
		return "", err
	}
	mismatch := fmt.Errorf("Папка %s содержит другие файлы этой версии. Проверь её или удали эту версию через параметры Windows.", dest)
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", mismatch
	}
	if e := verifyAudioBundle(src); e != nil {
		return "", e
	}
	if e := verifyAudioBundle(dest); e != nil {
		return "", e
	}
	for _, name := range bundleAssets() {
		x, err := bundleHash(filepath.Join(src, name))
		if err != nil {
			return "", err
		}
		y, err := bundleHash(filepath.Join(dest, name))
		if err != nil || x != y {
			return "", mismatch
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
