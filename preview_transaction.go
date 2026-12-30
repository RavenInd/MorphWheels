package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"example.com/gachiduo/internal/bundle"
)

// Publish the immutable record and verified incoming files with one directory
// rename. No path is read from JSON. Backups live next to the record, on the
// same volume as the destination. The wizard serializes all writers.
const previewManifest = "pending.json"

var errPreviewState = errors.New("Не удалось подтвердить незавершённое обновление. Сохрани резервную копию и повтори установку тем же установщиком")

type previewTxn struct {
	Before string
	After  string
	Mode   updateLaunch
	Watch  bool
}

func previewStage(dest string) string { return filepath.Join(filepath.Dir(dest), ".preview-"+version) }

func beginPreview(src, dest, expected string, mode updateLaunch, watch bool) (*previewTxn, error) {
	if audioPackagePin != "" || version != "0.22.0" || mode < updateClosed || mode > updateWindow {
		return nil, errPreviewState
	}
	old, err := previewDigest(dest)
	if err != nil || old != expected {
		return nil, errPreviewState
	}
	next, err := previewDigest(src)
	if err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dest), ".staging-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	fresh := filepath.Join(stage, "new")
	for _, name := range assets {
		if err = copyAsset(filepath.Join(src, name), filepath.Join(fresh, name)); err != nil {
			return nil, err
		}
	}
	if digest, e := previewDigest(fresh); e != nil || digest != next {
		return nil, errPreviewState
	}
	tx := &previewTxn{Before: old, After: next, Mode: mode, Watch: watch}
	data, err := json.Marshal(tx)
	if err != nil {
		return nil, err
	}
	if err = writeAtomic(filepath.Join(stage, previewManifest), data); err != nil {
		return nil, err
	}
	if err = os.Rename(stage, previewStage(dest)); err != nil {
		return nil, err
	}
	return tx, nil
}

func readPreview(dest string) (*previewTxn, error) {
	stage := previewStage(dest)
	st, err := os.Lstat(stage)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if audioPackagePin != "" || version != "0.22.0" || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, errPreviewState
	}
	path := filepath.Join(stage, previewManifest)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
		return nil, errPreviewState
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var tx previewTxn
	if json.Unmarshal(data, &tx) != nil || tx.Mode < updateClosed || tx.Mode > updateWindow {
		return nil, errPreviewState
	}
	return &tx, nil
}

func loadPreview(src, dest string) (*previewTxn, error) {
	tx, err := readPreview(dest)
	if err != nil || tx == nil {
		return nil, err
	}
	if _, err = tx.progress(src, dest); err != nil {
		return nil, err
	}
	return tx, nil
}

type previewMove struct{ from, to string }

func previewMoves(dest string) []previewMove {
	stage := previewStage(dest)
	moves := make([]previewMove, 0, 2*len(assets))
	for _, name := range assets {
		here := filepath.Join(dest, name)
		moves = append(moves, previewMove{here, filepath.Join(stage, name)}, previewMove{filepath.Join(stage, "new", name), here})
	}
	return moves
}

// A crash (including during rollback) leaves an exact prefix of moves.
// Rebuild BOTH bundle digests from their actual locations. Matching a
// single file or trusting the recorded step would permit mixed bundles.
func (tx *previewTxn) progress(src, dest string) (int, error) {
	if recorded, e := readPreview(dest); e != nil || recorded == nil || *recorded != *tx {
		return 0, errPreviewState
	}
	if hash, e := previewDigest(src); e != nil || hash != tx.After {
		return 0, errPreviewState
	}
	stage := previewStage(dest)
	fresh := filepath.Join(stage, "new")
	for _, dir := range []string{dest, stage, fresh} {
		if fi, e := os.Lstat(dir); e != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return 0, errPreviewState
		}
		if err := verifyAudioBundle(dir); err != nil {
			return 0, err
		}
	}
	prev, next := sha256.New(), sha256.New()
	done := 0
	for i, name := range assets {
		here, backup, newFile := filepath.Join(dest, name), filepath.Join(stage, name), filepath.Join(fresh, name)
		_, b := os.Lstat(backup)
		_, n := os.Lstat(newFile)
		_, d := os.Lstat(here)
		switch {
		case os.IsNotExist(b) && n == nil && d == nil: // untouched
			backup = here
		case b == nil && n == nil && os.IsNotExist(d) && done == 2*i: // between moves
			done++
		case b == nil && os.IsNotExist(n) && d == nil && done == 2*i: // replaced
			newFile = here
			done += 2
		default:
			return 0, errPreviewState
		}
		oldHash, e := bundle.Hash(backup)
		if e != nil {
			return 0, e
		}
		newHash, e := bundle.Hash(newFile)
		if e != nil {
			return 0, e
		}
		prev.Write(oldHash[:])
		next.Write(newHash[:])
	}
	if hex.EncodeToString(prev.Sum(nil)) != tx.Before || hex.EncodeToString(next.Sum(nil)) != tx.After {
		return 0, errPreviewState
	}
	return done, nil
}

func (tx *previewTxn) publish(src, dest string, rename func(string, string) error) error {
	done, err := tx.progress(src, dest)
	if err != nil {
		return err
	}
	moves := previewMoves(dest)
	for i := done; i < len(moves); i++ {
		if err = rename(moves[i].from, moves[i].to); err != nil {
			for j := i - 1; j >= 0; j-- {
				if undo := rename(moves[j].to, moves[j].from); undo != nil {
					return fmt.Errorf("Обновление прервано. Повтори установку для восстановления из %s. %w", previewStage(dest), errors.Join(err, undo))
				}
			}
			return fmt.Errorf("Обновление отменено. Предыдущие файлы возвращены. %w", err)
		}
	}
	if hash, e := previewDigest(dest); e != nil || hash != tx.After {
		return errPreviewState
	}
	return nil
}

// Retire the transaction atomically. Never recursively delete an existing
// directory supplied by the filesystem. Only remove validated payload names.
func (tx *previewTxn) finish(src, dest string, rollback bool) error {
	step, err := tx.progress(src, dest)
	if err != nil {
		return err
	}
	if (rollback && step != 0) || (!rollback && step != len(assets)*2) {
		return errPreviewState
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dest), ".retired-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	retired := filepath.Join(tmp, "files")
	if err = os.Rename(previewStage(dest), retired); err != nil {
		return err
	}
	old := retired
	if rollback {
		old = filepath.Join(retired, "new")
	}
	for _, name := range assets {
		os.Remove(filepath.Join(old, name))
	}
	os.Remove(filepath.Join(retired, previewManifest))
	os.Remove(filepath.Join(retired, "new"))
	os.Remove(retired)
	return nil
}

func commitPreview(src, dest string) error {
	tx, err := loadPreview(src, dest)
	if err != nil || tx == nil {
		return err
	}
	if !bundle.Known(tx.Before) {
		return errPreviewState
	}
	return tx.finish(src, dest, false)
}

// An interrupted wizard may still have a valid uninstall entry. Only a
// complete installation can retire its backup before removing its payload.
func retireBeforeRemoval(dest string) error {
	tx, err := readPreview(dest)
	if err != nil || tx == nil {
		return err
	}
	if !bundle.Known(tx.Before) {
		return errPreviewState
	}
	current, err := previewDigest(dest)
	if err != nil {
		return errPreviewState
	}
	switch current {
	case tx.Before:
		return tx.finish(filepath.Join(previewStage(dest), "new"), dest, true)
	case tx.After:
		return tx.finish(dest, dest, false)
	default:
		return errPreviewState
	}
}
