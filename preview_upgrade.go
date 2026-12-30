package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

// Preview builds shared the same 0.22.0 destination. Only accept complete
// bundles we actually shipped. The NSIS uninstaller and user files are not
// payload and are never replaced by this operation.
func previewDigest(dir string) (string, error) {
	st, e := os.Lstat(dir)
	if e != nil {
		return "", e
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("invalid preview directory")
	}
	if e = verifyAudioBundle(dir); e != nil {
		return "", e
	}
	h := sha256.New()
	for _, name := range assets {
		digest, e := bundleHash(filepath.Join(dir, name))
		if e != nil {
			return "", e
		}
		h.Write(digest[:])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

const (
	d11Digest = "fc0af15c1cca897a53f250e9f0c5caba20c4cf8c19725c562f75913d3f312fde"
	d12Digest = "3a42ef14c6e0bc4e677b098abe5afa18ba753e7195e5ebe5bd020a98768b2380"
	d13Digest = "ed61b6fe1ac1c0426be9347ac60b1ec084ffc039070f03046a5993e845ce6f70"
	d14Digest = "fd1429b5869375afb077e1db48be261121394d988f697c5bd927e3ec54698f27"
	d15Digest = "c8cdfccc9746d3ab9583c1c4f78b0b73faff718c2a8d6d1a6d498f7a437e31e5"
	d16Digest = "0515ff7c120aae817dbbfa3121a7f3575203765c77c851ab6b619a62d5f8f977"
)

func previousPreview(dir string) string {
	if audioPackagePin != "" || version != "0.22.0" {
		return ""
	}
	digest, err := previewDigest(dir)
	if err != nil {
		return ""
	}
	switch digest {
	case d11Digest, d12Digest, d13Digest, d14Digest, d15Digest, d16Digest:
		return digest
	}
	return ""
}

// Stage and verify all new assets before moving any old ones. On failure
// unwind in reverse order and retain the backup if a restore fails.
func replacePreview(src, dest, expected string, rename func(string, string) error) error {
	stage, err := os.MkdirTemp(filepath.Dir(dest), ".preview-")
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(stage)
		}
	}()
	ready, err := installBundle(src, stage)
	if err != nil {
		return err
	}
	if _, err = ensureBundle(src, stage); err != nil {
		return err
	}
	if digest, e := previewDigest(dest); e != nil || expected == "" || digest != expected {
		return fmt.Errorf("Состав предыдущей версии изменился. Установка остановлена")
	}
	type move struct{ from, to string }
	var moved []move
	for _, name := range assets {
		old := filepath.Join(dest, name)
		for _, m := range []move{{old, filepath.Join(stage, name)}, {filepath.Join(ready, name), old}} {
			if err = rename(m.from, m.to); err != nil {
				for i := len(moved) - 1; i >= 0; i-- {
					r := moved[i]
					if e := rename(r.to, r.from); e != nil {
						keep = true
						return fmt.Errorf("Не удалось вернуть файлы. Сохранена копия в %s. %w", stage, e)
					}
				}
				return fmt.Errorf("Обновление отменено. Предыдущие файлы возвращены. %w", err)
			}
			moved = append(moved, m)
		}
	}
	return nil
}

// A missing destination is a fresh install. Do not signal a client for a
// different or modified package. A repair of this exact build is eligible.
type updatePlan struct {
	installed bool
	replace   string
}

func planUpdate(src, dest string) (updatePlan, error) {
	if _, err := os.Lstat(dest); os.IsNotExist(err) {
		return updatePlan{}, nil
	} else if err != nil {
		return updatePlan{}, err
	}
	if prior := previousPreview(dest); prior != "" {
		return updatePlan{installed: true, replace: prior}, nil
	}
	current, err := previewDigest(dest)
	if err != nil {
		return updatePlan{}, fmt.Errorf("Не удалось проверить установленную версию. %w", err)
	}
	incoming, err := previewDigest(src)
	if err != nil {
		return updatePlan{}, err
	}
	if incoming != current {
		return updatePlan{}, fmt.Errorf("В папке %s обнаружены файлы неизвестной версии. Приложение и файлы оставлены без изменений", dest)
	}
	return updatePlan{installed: true}, nil
}

// Successful -wizard=prepare exit codes shared with installer/setup.nsi.
// The installer remembers this only for the current invocation.
type updateLaunch int

const (
	freshInstall updateLaunch = 0
	updateClosed updateLaunch = 10
	updateTray   updateLaunch = 11
	updateWindow updateLaunch = 12
)

// The startup watcher shares the backend executable. It has no studio
// listener or window. Neither a process name nor a busy port proves a session.
func (p updatePlan) launchMode(online, editor, overlay bool) updateLaunch {
	switch {
	case !p.installed:
		return freshInstall
	case !online:
		return updateClosed
	case editor:
		return updateWindow
	case overlay:
		return updateTray
	default:
		return updateClosed
	}
}
