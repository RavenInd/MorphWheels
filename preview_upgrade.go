package main

import (
	"fmt"
	"os"
	"path/filepath"

	"example.com/gachiduo/internal/bundle"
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
	return bundle.Digest(func(name string) string { return filepath.Join(dir, name) })
}

// A missing destination is a fresh install. Do not signal a client for a
// different or modified package. A repair of this exact build is eligible.
type updatePlan struct {
	installed bool
	replace   string
	pending   *previewTxn
}

func planUpdate(src, dest string) (updatePlan, error) {
	pending, err := loadPreview(src, dest)
	if err != nil {
		return updatePlan{}, err
	}
	if pending != nil {
		if !bundle.Known(pending.Before) {
			return updatePlan{}, errPreviewState
		}
		return updatePlan{installed: true, replace: pending.Before, pending: pending}, nil
	}
	if _, err := os.Lstat(dest); os.IsNotExist(err) {
		return updatePlan{}, nil
	} else if err != nil {
		return updatePlan{}, err
	}
	// A leftover user file is not proof of a running installation.
	// Never replace an unrelated uninstaller or follow its symlink.
	if st, e := os.Lstat(filepath.Join(dest, "Uninstall.exe")); e == nil && !st.Mode().IsRegular() || e != nil && !os.IsNotExist(e) {
		return updatePlan{}, errPreviewState
	}
	current, err := previewDigest(dest)
	if os.IsNotExist(err) && audioPackagePin == "" {
		_, installed, e := inspectBundle(src, dest)
		if e != nil {
			return updatePlan{}, e
		}
		return updatePlan{installed: installed}, nil
	}
	if err != nil {
		return updatePlan{}, fmt.Errorf("Не удалось проверить установленную версию. %w", err)
	}
	incoming, err := previewDigest(src)
	if err != nil {
		return updatePlan{}, err
	}
	if incoming != current {
		if audioPackagePin == "" && version == "0.22.0" && bundle.Known(current) {
			return updatePlan{installed: true, replace: current}, nil
		}
		return updatePlan{}, fmt.Errorf("В папке %s обнаружены файлы неизвестной версии. Приложение и файлы оставлены без изменений", dest)
	}
	return updatePlan{installed: true}, nil
}

// Successful -wizard=prepare exit codes shared with installer/setup.nsi.
// A pending preview also keeps this value across wizard restarts.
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
