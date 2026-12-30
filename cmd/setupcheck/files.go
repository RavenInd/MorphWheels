// Read-only companion for an interactive setup run. No local paths, device
// names or account identifiers are included in the report.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"example.com/gachiduo/internal/bundle"
)

var expected, previous string // linked by the Windows build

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

func payload(dest string) string {
	if s := fileState(dest, true); s != "есть" {
		return s
	}
	digest, count, failed, err := bundle.Scan(func(name string) string { return filepath.Join(dest, name) })
	if err != nil {
		return "не удалось сверить " + failed
	}
	if count == 0 {
		return "нет, папка осталась"
	}
	if digest == "" {
		return fmt.Sprintf("неполный комплект %d/%d", count, len(bundle.Files()))
	}
	label := "RC1"
	switch digest {
	case expected:
	case previous:
		label = fmt.Sprintf("D%d", bundle.Current-1)
	default:
		return "другая сборка или изменённые файлы"
	}
	return fmt.Sprintf("%s · %d/%d совпали", label, count, count)
}
