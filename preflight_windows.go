package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"example.com/gachiduo/internal/dotakeys"
)

func installedLauncher() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "MorphWheels", version, "MorphWheels.exe")
}
func steamLinkStatus() string {
	t, e := steamTarget()
	if e != nil {
		return "Профиль Steam не определён"
	}
	b, e := readSteam(t.file)
	if e != nil {
		return "Проверь профиль Steam"
	}
	v, e := launchOptions(b)
	if e != nil {
		return "Проверь параметры Dota 2"
	}
	if strings.Contains(strings.ToLower(v), "-steam-dota") {
		return "Старая команда 0.9.7. Нажми «Настроить Steam» до удаления старой версии"
	}
	if hasVoiceExec(v, t.id) {
		if !watcherEnabled(installedLauncher()) {
			return "Запуск напрямую · включи автозапуск для микрофона"
		}
		if dotakeys.ActiveSteamUser() != t.id {
			return "Войди в Steam для подготовки CFG"
		}
		if !dotaClosed() {
			return "Игра запущена · проверь микрофон в Dota 2"
		}
		file, e := configLibrary()
		if e == nil {
			if d, ok := activeVoiceStage(file, t.id); ok {
				if r, e := loadVoiceBackup(d.record); e == nil && !r.Temporary {
					if dir, id, e := dotakeys.LocalConfig(); e == nil && id == t.id {
						if v, e := findVoice(dir); e == nil && matchesVoice(v, r) {
							return "Микрофон уже настроен в VCFG"
						}
					}
				}
				if r, e := d.snapshot(); e == nil && d.ready(r) {
					return "CFG готов · можно запускать через Steam"
				}
			}
		}
		return "CFG не готов · проверь автозапуск и настройки звука"
	}
	return "Запуск напрямую · без голосового CFG"
}
func (s *Studio) toggleSteam(mode steamLaunchMode) (string, error) {
	if s.webOnly || s.keyPath != "" || !s.configuring.CompareAndSwap(false, true) {
		return "", errors.New("Настройка недоступна")
	}
	defer s.configuring.Store(false)
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(exe, installedLauncher()) {
		return "", errors.New("Для интеграции со Steam установи MorphWheels через мастер установки MorphWheels")
	}
	if mode == steamBefore && !watcherEnabled(exe) {
		return "", errors.New("Сначала включи автозапуск и сохрани настройки")
	}
	if err := configureSteam(filepath.Dir(s.file), mode); err != nil {
		return "", err
	}
	return steamLinkStatus(), nil
}

func voiceCFGPath(id string) (string, error) {
	if !validSteamID.MatchString(id) {
		return "", badSteam
	}
	root, e := dotaConfigDir(dotakeys.SteamRoots())
	if e != nil {
		return "", e
	}
	return filepath.Join(filepath.Dir(root), voiceFilename(id)), nil
}

func cleanupTemporary(id string, r voiceBackup) {
	data, e := voiceCFG(r.After)
	if e != nil {
		return
	}
	path, e := voiceCFGPath(id)
	if e == nil {
		_ = cleanupVoiceCFG(path, data)
	}
}

func (s *Studio) startupVoice(dir, id string, v voiceConfig, record string, r voiceBackup) error {
	path, e := voiceCFGPath(id)
	if e != nil {
		return e
	}
	guard := func() bool {
		d, i, err := dotakeys.LocalConfig()
		return err == nil && d == dir && i == id && watcherEnabled(installedLauncher()) && dotaClosed() && dotakeys.ActiveSteamUser() == id
	}
	return publishVoiceCFG(v, record, path, r, guard)
}

// Cache only the options and the set of occupied shortcuts, not sound data.
// Refresh on library changes so a large sound pack isn't decoded on game launch.
type launchCache struct {
	info    os.FileInfo
	session *session
}

func (c *launchCache) load(file string) *session {
	info, err := os.Stat(file)
	if err != nil {
		return nil
	}
	if c.info == nil || !os.SameFile(c.info, info) || c.info.ModTime() != info.ModTime() || c.info.Size() != info.Size() {
		v, e := loadLibrary(file)
		if e != nil {
			return nil
		}
		c.session = &session{lib: Library{Options: v.lib.Options}, shortcuts: v.shortcuts}
		c.info = info
	}
	return c.session
}
func configLibrary() (string, error) {
	root, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(root, "GachiDuo", "library.json"), nil
}
func activeVoiceStage(file, id string) (voiceStage, bool) {
	record := backupFile(filepath.Dir(file), id)
	path, e := voiceCFGPath(id)
	return voiceStage{record, path}, e == nil
}
func clearStages(file, keep string) {
	base := filepath.Join(filepath.Dir(file), "dota-voice")
	users, _ := os.ReadDir(base)
	for _, u := range users {
		id := u.Name()
		if id == keep || !u.IsDir() || !validSteamID.MatchString(id) {
			continue
		}
		if _, e := os.Lstat(backupFile(filepath.Dir(file), id) + ".ready"); e != nil {
			continue
		}
		if p, ok := activeVoiceStage(file, id); ok {
			_ = p.clear()
		}
	}
}
func activateStage(file string) {
	id := dotakeys.ActiveSteamUser()
	if id == "" {
		return
	}
	if p, ok := activeVoiceStage(file, id); ok {
		_ = p.activate(func() bool {
			dir, profile, e := dotakeys.LocalConfig()
			if e != nil || profile != id || dotakeys.ActiveSteamUser() != id {
				return false
			}
			v, e := findVoice(dir)
			r, err := p.snapshot()
			r.Temporary = true
			return e == nil && err == nil && matchesVoice(v, r)
		})
	}
}
func configuredVoiceExec(t steamUser) bool {
	b, e := readSteam(t.file)
	if e != nil {
		return false
	}
	options, e := launchOptions(b)
	return e == nil && hasVoiceExec(options, t.id)
}
func (c *launchCache) check(file, id string, mode voiceMode) error {
	v := c.load(file)
	if v == nil || !v.lib.Options.Autostart || v.lib.Options.Output == "" || usesBoundMic(v.lib.Options) {
		return badVoice
	}
	s := &Studio{file: file, ctx: context.Background(), background: true}
	s.current.Store(v)
	s.detect()
	_, e := s.changeVoice(false, true, mode, id)
	return e
}
func (c *launchCache) prepare(file, id string) {
	if !dotaClosed() {
		return
	}
	clearStages(file, id)
	if id == "" {
		return
	}
	record := backupFile(filepath.Dir(file), id)
	_, pending := os.Lstat(record + ".ready")
	_, approved := os.Lstat(record + ".auto")
	// Only a live rollback record proves we actually observed a game.
	// A manual cable selection while idle must not be mistaken for a crash.
	if live, e := loadVoiceBackup(record); e == nil && live.Temporary {
		if dir, profile, err := dotakeys.LocalConfig(); err == nil && id == profile && !isStudioOnline() && dotaClosed() {
			session := voiceSession{dir, id, record}
			_ = session.restore(func() bool { return session.sameProfile() && dotaClosed() })
		}
		return
	}
	if os.IsNotExist(pending) && os.IsNotExist(approved) {
		return
	}
	t, e := steamTarget()
	if e == nil && t.id == id && configuredVoiceExec(t) && c.check(file, id, voicePrepare) == nil {
		return
	}
	// Keep the snapshot if a game appeared during validation. Never disarm
	// a file that the engine may be opening.
	if dotaClosed() && pending == nil {
		if p, ok := activeVoiceStage(file, id); ok {
			_ = p.clear()
		}
	}
}

// Steam's own Play button is independent. Only our two entry points can
// withhold the launch request while an approved route is not ready.
func beforeLaunch() error {
	if !watcherEnabled(installedLauncher()) {
		return nil
	}
	file, e := configLibrary()
	if e != nil {
		return e
	}
	t, e := steamTarget()
	if e != nil {
		return e
	}
	if state, err := loadLibrary(file); err == nil && (state.lib.Options.Direct || usesBoundMic(state.lib.Options)) {
		return nil
	}
	record := backupFile(filepath.Dir(file), t.id)
	_, live := os.Lstat(record)
	_, auto := os.Lstat(record + ".auto")
	if os.IsNotExist(live) && os.IsNotExist(auto) {
		return nil
	}
	if dotakeys.ActiveSteamUser() != t.id {
		return errors.New("Войди в Steam перед запуском с микрофоном")
	}
	b, err := readSteam(t.file)
	if err != nil {
		return err
	}
	opts, err := launchOptions(b)
	if err != nil {
		return err
	}
	var c launchCache
	if os.IsNotExist(live) {
		if !hasVoiceExec(opts, t.id) {
			return nil
		}
		if err := c.check(file, t.id, voicePrepare); err != nil {
			return errors.New("Не удалось заранее подготовить CFG. Проверь «Звук» и «Настройки» или запусти игру напрямую через Steam")
		}
	}
	if err := c.check(file, t.id, voiceCheck); err != nil {
		return errors.New("Микрофон не готов. Проверь «Звук» и «Настройки» или запусти игру напрямую через Steam")
	}
	return nil
}

func retainStage(id, record string, r voiceBackup) bool {
	if !watcherEnabled(installedLauncher()) || dotakeys.ActiveSteamUser() != id {
		return false
	}
	path, e := voiceCFGPath(id)
	r.Temporary = false
	return e == nil && (voiceStage{record, path}).ready(r)
}
