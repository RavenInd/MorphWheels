package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// A game cfg contains one validated literal, never user commands or paths.
func voiceCFG(target string) ([]byte, error) {
	if !clean(target, 240) || strings.ContainsAny(target, "\"\\;\r\n\x00") || strings.Contains(target, "//") ||
		!(captureID.MatchString(target) || vbCapture.MatchString(target) && strings.Contains(strings.ToLower(target), "vb-audio")) {
		return nil, badVoice
	}
	return []byte("// GachiDuo temporary microphone v1\r\nvoice_device_override \"" + target + "\"\r\n"), nil
}
func cleanupVoiceCFG(path string, expected []byte) error {
	b, e := readVCFG(path)
	if e != nil {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return nil
		}
		return e
	}
	if !bytes.Equal(b, expected) {
		return errors.New("Существующий CFG не принадлежит MorphWheels")
	}
	return os.Remove(path)
}

// Link a complete, flushed file into place without replacing a concurrent
// writer. On volumes without hard links, fail closed instead of exposing a
// partially written command to a reader starting at the same instant.
func exclusiveFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".gachiduo-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}

// .ready belongs to the idle watcher. Only an observed game session uses
// change.json, so starting the editor cannot restore an unused snapshot.
type voiceStage struct{ record, path string }

func (p voiceStage) snapshot() (voiceBackup, error) {
	r, e := loadVoiceBackup(p.record + ".ready")
	if e != nil || !r.Temporary || !r.Repeat {
		return voiceBackup{}, badVoice
	}
	r.Temporary = false
	return r, nil
}
func (p voiceStage) ready(r voiceBackup) bool {
	old, e := p.snapshot()
	if e != nil || old != r || !repeatApproved(p.record, r) {
		return false
	}
	expected, e := voiceCFG(r.After)
	if e != nil {
		return false
	}
	data, e := readVCFG(p.path)
	return e == nil && bytes.Equal(data, expected)
}
func (p voiceStage) clear() error {
	if _, e := os.Lstat(p.record + ".ready"); os.IsNotExist(e) {
		return nil
	}
	r, e := p.snapshot()
	if e != nil {
		return e
	}
	data, e := voiceCFG(r.After)
	if e != nil {
		return e
	}
	if e = cleanupVoiceCFG(p.path, data); e != nil {
		return e
	}
	return os.Remove(p.record + ".ready")
}

// This is bookkeeping only. No game file or launch option is created here.
func (p voiceStage) activate(guard func() bool) error {
	r, e := p.snapshot()
	if e != nil || !p.ready(r) || !guard() {
		return badVoice
	}
	if e = os.Link(p.record+".ready", p.record); e != nil {
		existing, err := loadVoiceBackup(p.record)
		r.Temporary = true
		if err != nil || existing != r {
			return e
		}
	}
	return nil
}

func publishVoiceCFG(v voiceConfig, record, path string, r voiceBackup, guard func() bool) error {
	data, e := voiceCFG(r.After)
	if e != nil {
		return e
	}
	if r.Temporary || !r.Repeat || !repeatApproved(record, r) || !guard() || routeDetails(v, r) != r {
		return badVoice
	}
	if _, e = os.Lstat(record); !os.IsNotExist(e) {
		return badVoice
	}
	p := voiceStage{record, path}
	if p.ready(r) {
		return nil
	}
	if _, e = os.Lstat(path); !os.IsNotExist(e) {
		return errors.New("Имя файла голосового CFG уже занято")
	}
	if e = writeAtomic(record+".original", v.data); e != nil {
		return e
	}
	pending := r
	pending.Temporary = true
	raw, _ := json.Marshal(pending)
	// Reuse a validated snapshot if a shutdown interrupted publication
	// or the CFG disappeared. Never take over a different pending route.
	if old, err := p.snapshot(); err != nil || old != r {
		if e = exclusiveFile(record+".ready", raw); e != nil {
			return e
		}
	}
	now, e := readVCFG(v.path)
	_, stat := os.Lstat(record)
	if e != nil || !bytes.Equal(now, v.data) || !os.IsNotExist(stat) || !repeatApproved(record, r) || !guard() {
		return badVoice
	}
	if e = exclusiveFile(path, data); e != nil {
		if p.ready(r) {
			return nil
		}
		return e
	}
	if !p.ready(r) {
		_ = p.clear()
		return badVoice
	}
	return nil
}
func matchesVoice(v voiceConfig, r voiceBackup) bool {
	return filepath.Base(v.path) == r.File && ((!v.add && v.previous == r.After) || (r.Temporary && v.previous == r.Before && v.add == r.Added))
}
