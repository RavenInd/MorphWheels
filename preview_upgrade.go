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
	d17Digest = "f8ce180649bccafb0874ce3999a5e999d2a53243f03fa390c6342b1936a69fdc"
	d18Digest = "363a7f3debf033a2164be294894783ec90cd5afc6968ba4960df18eda7af3639"
	d19Digest = "9efea00dd9782d1d1b4f63ede04561ca8e6fa2bfe75caa714f5c9ec0ce3c532f"
	d20Digest = "552e93e7562862cb33cd840e0c7dc28138ab366ac43e18b030332e201ce1b093"
	d21Digest = "89962e26c0cc27d759a16b8cd9e9ac88e065f9e934bdb11e2747b9a1b731512f"
	d22Digest = "14fa78490bdb4fa59ac2fc804bacc87bcab7de76115a88e298cd2525171fe917"
)

func previousPreview(dir string) string {
	if audioPackagePin != "" || version != "0.22.0" {
		return ""
	}
	digest, err := previewDigest(dir)
	if err != nil {
		return ""
	}
	if knownPreview(digest) {
		return digest
	}
	return ""
}

func knownPreview(digest string) bool {
	switch digest {
	case d11Digest, d12Digest, d13Digest, d14Digest, d15Digest, d16Digest, d17Digest, d18Digest, d19Digest, d20Digest, d21Digest, d22Digest:
		return true
	}
	return false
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
		if !knownPreview(pending.Before) {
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
		if audioPackagePin == "" && version == "0.22.0" && knownPreview(current) {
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
