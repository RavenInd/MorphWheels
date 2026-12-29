package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Install only bundle assets, never nearby user files or another version.
var assets = []string{"MorphWheels.exe", "MorphWheelsClient.exe", "MorphAudioSend.exe", "MorphAudioCapture.dll", "README.md", "THIRD_PARTY_NOTICES.txt"}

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
	files := append([]string{}, assets...)
	for _, f := range files {
		if e := copyAsset(filepath.Join(src, f), filepath.Join(stage, f)); e != nil {
			return "", e
		}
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
	for _, name := range assets {
		a, b := filepath.Join(src, name), filepath.Join(dest, name)
		sa, e := os.Lstat(a)
		if e != nil {
			return "", e
		}
		sb, e := os.Lstat(b)
		if e != nil || !sa.Mode().IsRegular() || !sb.Mode().IsRegular() || sa.Size() == 0 || sa.Size() > 32<<20 || sa.Size() != sb.Size() {
			return "", mismatch
		}
		x, e := os.ReadFile(a)
		if e != nil {
			return "", e
		}
		y, e := os.ReadFile(b)
		if e != nil || !bytes.Equal(x, y) {
			return "", mismatch
		}
	}
	return dest, nil
}
