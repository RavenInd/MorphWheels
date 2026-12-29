package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/dotakeys"
)

// Scope: the active account's local preferences only. Keep surrounding
// bytes intact, including CRLF, BOM, comments and display settings.
var (
	voiceLine  = regexp.MustCompile(`(?im)^[ \t]*"voice_device_override"[ \t]+"([^"\r\n]*)"[ \t]*(?://[^\r\n]*)?\r?$`)
	voiceKey   = regexp.MustCompile(`(?i)\bvoice_device_override\b`)
	configName = regexp.MustCompile(`(?i)^[a-z0-9_]*convars[a-z0-9_]*\.vcfg$`)
	audioLine  = regexp.MustCompile(`(?im)^([ \t]*)"sound_device_override"[ \t]+"[^"\r\n]*"[ \t]*\r?\n`)
	varsBlock  = regexp.MustCompile(`(?im)^[ \t]*"convars"[ \t\r\n]*\{`)
	captureID  = regexp.MustCompile(`(?i)^\{0\.0\.1\.00000000\}\.\{[a-f0-9-]{36}\}$`)
	badVoice   = errors.New("Не удалось однозначно определить настройку микрофона. Файлы игры не изменены")
)

type voiceConfig struct {
	path     string
	data     []byte
	from, to int
	previous string
	add      bool
}

func readVCFG(path string) ([]byte, error) {
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 4<<20 || st.Mode().Perm()&0200 == 0 {
		return nil, badVoice
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if e != nil || len(b) > 4<<20 || bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return nil, badVoice
	}
	return b, nil
}
func findVoice(dir string) (voiceConfig, error) {
	var hit, insert voiceConfig
	entries, e := os.ReadDir(dir)
	if e != nil {
		return hit, e
	}
	for _, item := range entries {
		if !configName.MatchString(item.Name()) {
			continue
		}
		file := filepath.Join(dir, item.Name())
		b, e := readVCFG(file)
		if e != nil {
			return voiceConfig{}, e
		}
		v := voiceConfig{path: file, data: b}
		if voiceKey.Match(b) {
			if !dotakeys.ValidConfig(b) {
				return voiceConfig{}, badVoice
			}
			m := voiceLine.FindSubmatchIndex(b)
			if hit.path != "" || m == nil || len(voiceKey.FindAllIndex(b, 2)) != 1 {
				return voiceConfig{}, badVoice
			}
			v.from, v.to = m[2], m[3]
			v.previous = string(b[v.from:v.to])
			if !clean(v.previous, 512) || strings.ContainsAny(v.previous, "\\;") {
				return voiceConfig{}, badVoice
			}
			hit = v
		} else if strings.EqualFold(item.Name(), "machine_convars.vcfg") {
			// Insert only next to an existing audio setting inside a known convars block.
			blocks := varsBlock.FindAllIndex(b, 2)
			lines := audioLine.FindAllSubmatchIndex(b, 2)
			if dotakeys.ValidConfig(b) && len(blocks) == 1 && len(lines) == 1 && blocks[0][1] <= lines[0][0] && !regexp.MustCompile(`(?m)^[ \t]*[{}]`).Match(b[blocks[0][1]:lines[0][0]]) {
				v.from = lines[0][1]
				v.to = v.from
				v.add = true
				insert = v
			}
		}
	}
	if hit.path != "" {
		return hit, nil
	}
	if insert.path != "" {
		return insert, nil
	}
	return voiceConfig{}, badVoice
}
func cableMic(devs []audio.Endpoint, output string) (audio.Endpoint, error) {
	id, _ := cableEndpoints(devs)
	if id != "" && output == id {
		for _, d := range devs {
			if d.Input && vbCapture.MatchString(d.Name) && strings.Contains(strings.ToLower(d.Name), "vb-audio") && clean(d.Name, 240) && !strings.ContainsAny(d.Name, "\"\\;") {
				return d, nil
			}
		}
	}
	return audio.Endpoint{}, errors.New("Выбери CABLE Input в разделе «Звук». Нужна одна активная пара VB-CABLE")
}
func (v voiceConfig) replace(value string) []byte {
	if v.add {
		m := audioLine.FindSubmatch(v.data)
		nl := "\n"
		if bytes.HasSuffix(m[0], []byte("\r\n")) {
			nl = "\r\n"
		}
		value = string(m[1]) + "\"voice_device_override\"\t\t\"" + value + "\"" + nl
	}
	return bytes.Join([][]byte{v.data[:v.from], []byte(value), v.data[v.to:]}, nil)
}
func (v voiceConfig) target(d audio.Endpoint) string {
	if captureID.MatchString(v.previous) && captureID.MatchString(d.ID) {
		return d.ID
	}
	return d.Name
}

type voiceBackup struct {
	Temporary           bool `json:",omitempty"`
	Repeat              bool
	File, Before, After string
	Added               bool
	// The user-approved optional PTT route. Never store captured audio.
	Mic, Output, Team, Party string
}

func backupFile(root, id string) string { return filepath.Join(root, "dota-voice", id, "change.json") }
func loadVoiceBackup(path string) (voiceBackup, error) {
	var r voiceBackup
	b, e := os.ReadFile(path)
	if e != nil {
		return r, e
	}
	if len(b) > 16384 || json.Unmarshal(b, &r) != nil || !configName.MatchString(r.File) || !clean(r.Before, 512) || strings.ContainsAny(r.Before, "\\\";") || r.After == "" {
		return voiceBackup{}, badVoice
	}
	return r, nil
}
func commitVoice(v voiceConfig, after []byte, guard func() bool) error {
	if !dotakeys.ValidConfig(after) {
		return badVoice
	}
	if !guard() {
		return errors.New("Закрой Dota 2 и проверь активный профиль Steam")
	}
	b, e := readVCFG(v.path)
	if e != nil || !bytes.Equal(b, v.data) {
		return errors.New("Конфиг изменился. Повтори проверку")
	}
	if e = writeAtomic(v.path, after); e != nil {
		return e
	}
	b, e = readVCFG(v.path)
	if e != nil || !bytes.Equal(b, after) {
		return errors.New("Не удалось подтвердить запись. Проверь резервную копию")
	}
	return nil
}
func applyVoice(v voiceConfig, record string, r voiceBackup, guard func() bool) error {
	if r.After == "" || !clean(r.After, 512) || strings.ContainsAny(r.After, "\\\";") {
		return badVoice
	}
	if v.previous == r.After {
		return errors.New("CABLE Output уже указан в конфиге")
	}
	if _, e := os.Lstat(record); !os.IsNotExist(e) {
		return errors.New("Сначала верни предыдущую настройку или проверь сохранённую копию")
	}
	r.File = filepath.Base(v.path)
	r.Before = v.previous
	r.Added = v.add
	if e := writeAtomic(record+".original", v.data); e != nil {
		return e
	}
	data, e := json.Marshal(r)
	if e != nil {
		return e
	}
	if e = exclusiveFile(record, data); e != nil {
		return e
	}
	if e = commitVoice(v, v.replace(r.After), guard); e != nil {
		if b, err := readVCFG(v.path); err == nil && bytes.Equal(b, v.data) {
			os.Remove(record)
		}
		return e
	}
	return nil
}
func restoreVoice(v voiceConfig, record string, guard func() bool) error {
	r, e := loadVoiceBackup(record)
	if e != nil {
		return e
	}
	if r.File != filepath.Base(v.path) {
		return badVoice
	}
	if v.previous == r.Before && v.add == r.Added {
		return os.Remove(record)
	}
	if v.add || v.previous != r.After {
		return fmt.Errorf("В Dota выбран другой микрофон. Настройка сохранена без изменений")
	}
	after := v.replace(r.Before)
	if r.Added {
		m := voiceLine.FindStringIndex(string(v.data))
		if m == nil {
			return badVoice
		}
		end := m[1]
		if end < len(v.data) && v.data[end] == '\n' {
			end++
		}
		after = bytes.Join([][]byte{v.data[:m[0]], v.data[end:]}, nil)
	}
	if e = commitVoice(v, after, guard); e != nil {
		return e
	}
	return os.Remove(record)
}

func manualAllowed(r *voiceBackup, output, name, team, party string) bool {
	return r.Mic != "" && r.Output != "" && r.Output == output && name != "" && ((name == team && name == r.Team) || (name == party && name == r.Party))
}
