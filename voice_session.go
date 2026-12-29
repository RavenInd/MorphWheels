package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"example.com/gachiduo/internal/dotakeys"
)

// A profile is pinned before editing. Never substitute the currently
// signed-in user's file when the profile changes during a session.
type voiceSession struct{ dir, id, record string }

func (s *Studio) trackVoice(dir, id, record string) {
	s.voiceSession.Store(&voiceSession{dir, id, record})
}
func (v voiceSession) sameProfile() bool {
	d, id, e := dotakeys.ProfileConfig(v.id)
	return e == nil && d == v.dir && id == v.id
}
func routeDetails(v voiceConfig, r voiceBackup) voiceBackup {
	r.File = filepath.Base(v.path)
	r.Before = v.previous
	r.Added = v.add
	return r
}
func repeatApproved(file string, want voiceBackup) bool {
	old, e := loadVoiceBackup(file + ".auto")
	return e == nil && old == want && old.Repeat
}
func forgetAuto(file string) error {
	if e := os.Remove(file + ".auto"); e != nil && !os.IsNotExist(e) {
		return e
	}
	return writeAtomic(file+".asked", []byte("restored"))
}
func (p voiceSession) restore(guard func() bool) error {
	if !guard() {
		return errors.New("Профиль или игра недоступны для возврата микрофона")
	}
	r, e := loadVoiceBackup(p.record)
	if e != nil {
		return e
	}
	v, e := findVoice(p.dir)
	if e != nil {
		return e
	}
	if filepath.Base(v.path) != r.File {
		return badVoice
	}
	if r.Temporary && (!matchesVoice(v, r) || !retainStage(p.id, p.record, r)) {
		cleanupTemporary(p.id, r)
	}
	if !matchesVoice(v, r) {
		// User edits take precedence. Retain the original backup for inspection,
		// retire the pending operation and prevent replay on a later launch.
		if !guard() {
			return badVoice
		}
		if e := forgetAuto(p.record); e != nil {
			return e
		}
		return os.Rename(p.record, p.record+".superseded")
	}
	if e := restoreVoice(v, p.record, guard); e != nil {
		return e
	}
	if r.Repeat {
		r.Temporary = false
		data, e := json.Marshal(r)
		if e != nil {
			return e
		}
		return writeAtomic(p.record+".auto", data)
	}
	return nil
}

const (
	exitNormal int32 = iota
	exitWaiting
	exitClosing
)

func (s *Studio) pendingVoice() bool { return s.voiceSession.Load() != nil }
func (s *Studio) waiting() bool      { return s.exitMode.Load() == exitWaiting }
func (s *Studio) leaving() bool      { return s.exitMode.Load() != exitNormal }
func (s *Studio) resumeSession() bool {
	if !s.exitMode.CompareAndSwap(exitWaiting, exitNormal) {
		return false
	}
	s.note("Отложенный выход отменён")
	return true
}

// All ordinary exit paths share this decision. Keep physical PTT available
// while waiting, but suppress wheel actions, previews and automatic input.
func (s *Studio) requestExit(force bool) (string, error) {
	if s.configuring.Load() {
		return "", errors.New("Заверши настройку микрофона в открытом окне")
	}
	return s.decideExit(force, s.pendingVoice() && !dotaClosed())
}
func (s *Studio) decideExit(force, busy bool) (string, error) {
	if !force && busy {
		if s.exitMode.CompareAndSwap(exitNormal, exitWaiting) {
			s.stopAll()
			s.note("Выход после Dota 2 · колёса отключены")
			go s.waitForGame()
		}
		if s.waiting() {
			return "waiting", nil
		}
	}
	if s.exitMode.Swap(exitClosing) != exitClosing {
		s.stopAll()
		time.AfterFunc(150*time.Millisecond, s.exit)
	}
	if busy && force {
		return "deferred", nil
	}
	return "closing", nil
}
func (s *Studio) waitForGame() {
	tick := time.NewTicker(800 * time.Millisecond)
	defer tick.Stop()
	stable := 0
	for s.waiting() {
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
			if !dotaClosed() {
				stable = 0
				continue
			}
			stable++
			if stable >= 2 {
				if s.exitMode.CompareAndSwap(exitWaiting, exitClosing) {
					s.exit()
				}
				return
			}
		}
	}
}

// Recover a prior forced termination or a 0.9.3 backup for the active
// profile. Do not immediately undo recovery by reapplying the cable.
func (s *Studio) recoverVoice() bool {
	if s.webOnly || s.keyPath != "" {
		return false
	}
	dir, id, e := dotakeys.LocalConfig()
	if e != nil {
		return false
	}
	record := backupFile(filepath.Dir(s.file), id)
	old, e := loadVoiceBackup(record)
	if e != nil {
		return false
	}
	s.trackVoice(dir, id, record)
	if !dotaClosed() {
		return true
	}
	p := s.voiceSession.Load()
	if e := p.restore(func() bool { return p.sameProfile() && dotaClosed() }); e != nil {
		s.note("Не удалось завершить прошлый возврат микрофона. Проверь «Звук»")
	} else {
		s.voiceSession.Store(nil)
		if !old.Repeat {
			return false
		}
		s.note("Завершена предыдущая настройка. Для кабеля открой «Звук → Настроить Dota 2»")
	}
	return true
}
func (s *Studio) finishVoice() {
	if !s.pendingVoice() {
		return
	}
	s.save.Lock()
	defer s.save.Unlock()
	p := s.voiceSession.Load()
	if p == nil || !dotaClosed() {
		return
	}
	var e error
	for i := 0; i < 3; i++ {
		if !dotaClosed() {
			return
		}
		if e = p.restore(func() bool { return p.sameProfile() && dotaClosed() }); e == nil {
			s.voiceSession.Store(nil)
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	fatalNotice("Не удалось подтвердить возврат микрофона. Закрой Dota, открой Steam в том же профиле и запусти MorphWheels снова.\n" + e.Error())
}
