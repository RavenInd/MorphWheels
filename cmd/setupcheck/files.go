// Read-only companion for an interactive setup run. No local paths, device
// names or account identifiers are included in the report.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

var expected, previous string // linked by the Windows build
var assets = []string{"MorphWheels.exe", "MorphWheelsClient.exe", "MorphSession.exe", "MorphAudioSend.exe", "MorphAudioCapture.dll", "README.md", "THIRD_PARTY_NOTICES.txt"}

func fileState(path string, dir bool) string {
	st, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return "нет"
	}
	if e != nil {
		return "ошибка чтения"
	}
	if dir && st.IsDir() || !dir && st.Mode().IsRegular() {
		return "есть"
	}
	return "другой тип"
}

func hashFile(path string, info os.FileInfo) ([]byte, error) {
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > 32<<20 {
		return nil, os.ErrInvalid
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	if st, e := f.Stat(); e != nil || !os.SameFile(st, info) {
		return nil, os.ErrInvalid
	}
	h := sha256.New()
	if n, err := io.Copy(h, io.LimitReader(f, info.Size()+1)); err != nil || n != info.Size() {
		return nil, os.ErrInvalid
	}
	return h.Sum(nil), nil
}

func payload(dest string) string {
	if s := fileState(dest, true); s != "есть" {
		return s
	}
	sum := sha256.New()
	count := 0
	for _, name := range assets {
		path := filepath.Join(dest, name)
		st, e := os.Lstat(path)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return "ошибка проверки"
		}
		b, e := hashFile(path, st)
		if e != nil {
			return "не удалось сверить " + name
		}
		sum.Write(b)
		count++
	}
	if count == 0 {
		return "нет, папка осталась"
	}
	if count != len(assets) {
		return fmt.Sprintf("неполный комплект %d/%d", count, len(assets))
	}
	switch hex.EncodeToString(sum.Sum(nil)) {
	case expected:
		return "D24 · 7/7 совпали"
	case previous:
		return "D23 · 7/7 совпали"
	default:
		return "другая сборка или изменённые файлы"
	}
}
