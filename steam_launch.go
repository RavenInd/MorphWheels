package main

import (
	"bytes"
	"errors"
	"os"
	"regexp"
	"strings"
)

type steamLaunchMode int

const (
	steamBasic steamLaunchMode = iota
	steamBefore
	steamDetach
	steamUninstall
)

func launchOptions(b []byte) (string, error) {
	span, e := launchSpan(b)
	if e != nil {
		return "", e
	}
	return string(b[span.start:span.end]), nil
}

var validSteamID = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)

func voiceFilename(id string) string { return "gachiduo_voice_" + id + ".cfg" }
func voiceExec(id string) string     { return "+exec " + voiceFilename(id) }

// Only recognize the exact command format written by 0.9.7. A third-party
// wrapper may have its own argument syntax and must not be reinterpreted.
func withoutLegacy(v string) (string, error) {
	t := strings.TrimLeft(v, " \t")
	const end = `\" -steam-dota %command%`
	if strings.HasPrefix(t, `\"`) {
		i := strings.Index(t, end)
		if i > 2 {
			path := strings.ToLower(strings.ReplaceAll(t[2:i], `\\`, `\`))
			tail := t[i+len(end):]
			if strings.HasSuffix(path, `\gachiduo\0.9.7\gachiduo.exe`) && !strings.ContainsAny(path, "\"\r\n") &&
				(tail == "" || tail[0] == ' ' || tail[0] == '\t') {
				return strings.TrimPrefix(tail, " "), nil
			}
		}
	}
	if strings.Contains(strings.ToLower(v), "-steam-dota") {
		return "", errors.New("Найден изменённый запуск GachiDuo. В Steam убери старую команду до %command% включительно")
	}
	return v, nil
}
func hasVoiceExec(value, id string) bool {
	i := strings.Index(" "+value+" ", " "+voiceExec(id)+" ")
	return i >= 0 && strings.Count(value[:i], `\"`)%2 == 0
}
func stripVoiceExec(v, id string) (string, error) {
	if strings.HasSuffix(v, " "+voiceExec(id)) || v == voiceExec(id) {
		return strings.TrimSuffix(strings.TrimSuffix(v, voiceExec(id)), " "), nil
	}
	// Retain new parameters that the user appended after our two tokens.
	if strings.HasPrefix(v, voiceExec(id)+" ") {
		return strings.TrimPrefix(v, voiceExec(id)+" "), nil
	}
	if i := strings.Index(v, " "+voiceExec(id)+" "); i >= 0 {
		if strings.Count(v[:i], `\"`)%2 != 0 {
			return "", badSteam
		}
		return v[:i] + v[i+1+len(voiceExec(id)):], nil
	}
	if strings.Contains(strings.ToLower(v), voiceFilename(id)) {
		return "", errors.New("Изменён параметр голосового CFG. Проверь параметры Steam")
	}
	return v, nil
}

func planSteam(b []byte, id string, mode steamLaunchMode) ([]byte, error) {
	if !validSteamID.MatchString(id) {
		return nil, badSteam
	}
	span, e := launchSpan(b)
	if e != nil {
		return nil, e
	}
	old := string(b[span.start:span.end])
	base, e := withoutLegacy(old)
	if e != nil {
		return nil, e
	}
	want := mode == steamBefore || mode == steamBasic && hasVoiceExec(base, id)
	base, e = stripVoiceExec(base, id)
	if e != nil {
		return nil, e
	}
	if mode == steamUninstall || mode == steamDetach {
		if old == base {
			return b, nil
		}
		return span.patch(b, base, false), nil
	}
	if want && strings.Contains(strings.ToLower(base), "voice_device_override") {
		return nil, errors.New("В Steam уже задан вход голосового чата. Твой выбор сохранён")
	}
	plain := b
	if old != base {
		plain = span.patch(b, base, false)
	}
	plain, _, e = planFlag(plain)
	if e != nil {
		return nil, e
	}
	if !want {
		return plain, nil
	}
	cur, e := launchSpan(plain)
	if e != nil {
		return nil, e
	}
	value := string(plain[cur.start:cur.end]) + " " + voiceExec(id)
	if len(value) > 8192 {
		return nil, badSteam
	}
	next := cur.patch(plain, value, false)
	if got, e := launchOptions(next); e != nil || got != value {
		return nil, badSteam
	}
	return next, nil
}
func writeOptions(path string, b, next []byte, closed func() bool) error {
	if bytes.Equal(b, next) {
		return nil
	}
	if !closed() {
		return errors.New("Закрой Steam и Dota 2")
	}
	cur, e := readSteam(path)
	if e != nil || !bytes.Equal(cur, b) || !closed() {
		return errors.New("Steam запущен или параметры уже изменились")
	}
	if e = writeAtomic(path, next); e != nil {
		return e
	}
	got, e := readSteam(path)
	if e != nil || !bytes.Equal(got, next) {
		return errors.New("Не удалось подтвердить параметры Steam")
	}
	return nil
}
func applySteamMode(path, record, id string, mode steamLaunchMode, closed func() bool) error {
	if mode == steamUninstall {
		return restoreSteamLaunch(path, record, id, closed)
	}
	b, e := readSteam(path)
	if e != nil {
		return e
	}
	// First remove the mandatory executable. Even if adding the optional
	// command later fails, the game can launch without this app.
	if e = recoverFlag(path, record, b, closed); e != nil {
		return e
	}
	v, e := launchOptions(b)
	if e != nil {
		return e
	}
	base, e := withoutLegacy(v)
	if e != nil {
		return e
	}
	if base != v {
		span, _ := launchSpan(b)
		next := span.patch(b, base, false)
		if e = writeOptions(path, b, next, closed); e != nil {
			return e
		}
		b = next
	}
	planned, e := planSteam(b, id, mode)
	if e != nil {
		return e
	}
	if mode == steamDetach {
		if err := writeOptions(path, b, planned, closed); err != nil {
			return err
		}
		// Detaching the optional CFG leaves the original GSI flag in place.
		if c, err := readLaunchChange(record + ".voice"); err == nil {
			if original, e := undoLaunchChange(planned, id, c, true); e == nil && bytes.Equal(planned, original) && closed() {
				return os.Remove(record + ".voice")
			}
		}
		return nil
	}
	if bytes.Equal(b, planned) {
		return nil
	}
	// Keep the existing GSI rollback record independent of the optional CFG.
	if !hasVoiceExec(base, id) {
		if e = updateFlag(path, record, false, closed); e != nil {
			return e
		}
		b, e = readSteam(path)
		if e != nil {
			return e
		}
		planned, e = planSteam(b, id, mode)
		if e != nil {
			return e
		}
	}
	if mode == steamBefore {
		if e := recordVoiceLaunch(record, id, b, planned); e != nil {
			return e
		}
	}
	return writeOptions(path, b, planned, closed)
}
