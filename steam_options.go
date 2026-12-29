package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const gsiFlag = "-gamestateintegration"

var badSteam = errors.New("Не удалось однозначно прочитать параметры Dota 2 в Steam")

type optionSpan struct {
	start, end int
	present    bool
}
type optionChange struct {
	Before, After string
	Existed       bool
}

// Keep byte offsets. Never reserialize the rest of the user's Steam data.
func launchSpan(b []byte) (optionSpan, error) {
	var out optionSpan
	if len(b) > 32<<20 || bytes.IndexByte(b, 0) >= 0 {
		return out, badSteam
	}
	i := 0
	if bytes.HasPrefix(b, []byte{239, 187, 191}) {
		i = 3
	}
	skip := func() {
		for i < len(b) {
			if b[i] == '/' && i+1 < len(b) && b[i+1] == '/' {
				for i < len(b) && b[i] != '\n' {
					i++
				}
				continue
			}
			if !strings.ContainsRune(" \n\t\r", rune(b[i])) {
				break
			}
			i++
		}
	}
	quoted := func() (int, int, bool) {
		if i >= len(b) || b[i] != '"' {
			return 0, 0, false
		}
		i++
		a := i
		for i < len(b) {
			if b[i] == '"' {
				i++
				return a, i - 1, true
			}
			if b[i] == '\\' {
				i++
			}
			i++
		}
		return 0, 0, false
	}
	names := []string{"UserLocalConfigStore", "Software", "Valve", "Steam", "apps", "570"}
	seen := [6]bool{}
	var walk func(int, bool) bool
	walk = func(depth int, matched bool) bool {
		if depth > 64 {
			return false
		}
		for {
			skip()
			if i == len(b) {
				return depth == 0
			}
			if i > len(b) {
				return false
			}
			if b[i] == '}' {
				i++
				return depth > 0
			}
			a, z, ok := quoted()
			if !ok {
				return false
			}
			key := string(b[a:z])
			skip()
			if i >= len(b) {
				return false
			}
			step := matched && depth < len(names) && strings.EqualFold(key, names[depth])
			option := matched && depth == len(names) && strings.EqualFold(key, "LaunchOptions")
			if step {
				if seen[depth] || b[i] != '{' {
					return false
				}
				seen[depth] = true
			}
			if b[i] == '{' {
				if option {
					return false
				}
				i++
				if step && depth == 5 {
					out.start = i
					out.end = i
				}
				if !walk(depth+1, step) {
					return false
				}
			} else {
				a, z, ok = quoted()
				if !ok {
					return false
				}
				if option {
					if out.present || z-a > 8192 || !utf8.Valid(b[a:z]) {
						return false
					}
					out = optionSpan{a, z, true}
				}
			}
		}
	}
	if !walk(0, true) || !seen[5] {
		return optionSpan{}, badSteam
	}
	return out, nil
}
func (s optionSpan) patch(b []byte, newValue string, remove bool) []byte {
	a, z := s.start, s.end
	if remove {
		// Remove only this pair, preserving other entries and inline comments.
		left := bytes.TrimRight(b[:a-1], " \t\r\n")
		a = len(left) - len(`"LaunchOptions"`)
		// The installer inserts an indented line directly after the app's opening brace.
		for _, nl := range []string{"\r\n", "\n"} {
			indent := nl + strings.Repeat("\t", 6)
			if bytes.HasSuffix(left[:a], []byte("{"+indent)) {
				a -= len(indent)
				break
			}
		}
		z++
		newValue = ""
	} else if !s.present {
		nl := "\n"
		if bytes.Contains(b, []byte("\r\n")) {
			nl = "\r\n"
		}
		newValue = nl + strings.Repeat("\t", 6) + `"LaunchOptions"` + "\t\t\"" + newValue + `"`
	}
	return append(append(append([]byte{}, b[:a]...), newValue...), b[z:]...)
}
func planFlag(b []byte) ([]byte, optionChange, error) {
	span, e := launchSpan(b)
	if e != nil {
		return nil, optionChange{}, e
	}
	old := string(b[span.start:span.end])
	if strings.ContainsAny(old, "\r\n") || strings.Contains(strings.ToLower(old), "%command%") {
		return nil, optionChange{}, errors.New("В Steam задан особый сценарий запуска. Сохранил его без изменений")
	}
	quoted := false
	for _, field := range strings.Fields(old) {
		if !quoted && (strings.EqualFold(field, gsiFlag) || strings.EqualFold(field, `\"`+gsiFlag+`\"`)) {
			return b, optionChange{}, nil
		}
		if strings.Count(field, `\"`)%2 != 0 {
			quoted = !quoted
		}
	}
	if quoted {
		return nil, optionChange{}, badSteam
	}
	next := old
	if next != "" && !strings.HasSuffix(next, " ") && !strings.HasSuffix(next, "\t") {
		next += " "
	}
	next += gsiFlag
	if len(next) > 8192 {
		return nil, optionChange{}, badSteam
	}
	return span.patch(b, next, false), optionChange{old, next, span.present}, nil
}
func readSteam(path string) ([]byte, error) {
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 32<<20 {
		return nil, badSteam
	}
	return os.ReadFile(path)
}
func hasFlagRecord(record string) bool {
	for _, p := range []string{record, record + ".pending"} {
		if _, e := os.Lstat(p); !os.IsNotExist(e) {
			return true
		}
	}
	return false
}

// The VDF and journal live on potentially different volumes. Recover the
// rename gap only when the exact edit can be derived from the saved options.
func recoverFlag(path, record string, current []byte, closed func() bool) error {
	pending := record + ".pending"
	st, err := os.Lstat(pending)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > 128<<10 {
		return badSteam
	}
	raw, err := os.ReadFile(pending)
	var c optionChange
	if err != nil || json.Unmarshal(raw, &c) != nil || c.After == "" || (!c.Existed && c.Before != "") {
		return badSteam
	}
	span, err := launchSpan(current)
	if err != nil {
		return err
	}
	value := string(current[span.start:span.end])
	original := span.present == c.Existed && value == c.Before
	applied := span.present && value == c.After
	if !original && !applied {
		return errors.New("Параметры Steam изменились. Сохранены настройки и журнал восстановления")
	}
	base := current
	if applied {
		base = span.patch(current, c.Before, !c.Existed)
	}
	_, plan, err := planFlag(base)
	if err != nil || plan != c {
		return badSteam
	}
	if !closed() {
		return errors.New("Сначала закрой Steam и Dota 2")
	}
	now, err := readSteam(path)
	if err != nil || !bytes.Equal(now, current) {
		return badSteam
	}
	if original {
		return os.Remove(pending)
	}
	if _, err = os.Lstat(record); !os.IsNotExist(err) {
		existing, err := os.ReadFile(record)
		if err != nil || !bytes.Equal(existing, raw) {
			return badSteam
		}
		return os.Remove(pending)
	}
	return os.Rename(pending, record)
}

func updateFlag(path, record string, remove bool, closed func() bool) error {
	if !closed() {
		return errors.New("Сначала закрой Steam и Dota 2")
	}
	before, e := readSteam(path)
	if e != nil {
		return e
	}
	if e = recoverFlag(path, record, before, closed); e != nil {
		return e
	}
	var next []byte
	var change optionChange
	if remove {
		raw, e := os.ReadFile(record)
		if os.IsNotExist(e) {
			return nil
		}
		if e != nil || json.Unmarshal(raw, &change) != nil || change.After == "" {
			return badSteam
		}
		span, e := launchSpan(before)
		if e != nil {
			return e
		}
		if !span.present || string(before[span.start:span.end]) != change.After {
			return errors.New("Параметры запуска уже изменены. Сохранил их без отката")
		}
		if !change.Existed && change.Before != "" {
			return badSteam
		}
		next = span.patch(before, change.Before, !change.Existed)
		verify, derived, err := planFlag(next)
		if err != nil || derived != change || (!bytes.Equal(verify, before) && change.Existed) {
			return badSteam
		}
	} else {
		next, change, e = planFlag(before)
		if e != nil || change.After == "" {
			return e
		}
		// Stage a rollback record but do not claim a flag that was never written.
		if _, err := launchSpan(next); err != nil {
			return err
		}
		raw, _ := json.Marshal(change)
		pending := record + ".pending"
		if e = writeAtomic(pending, raw); e != nil {
			return e
		}
		// Keep the journal after any ambiguous write or failed rename.
	}
	// Re-read immediately before commit so concurrent edits are not lost.
	now, e := readSteam(path)
	if e != nil || !bytes.Equal(now, before) || !closed() {
		if !remove && e == nil && bytes.Equal(now, before) {
			_ = os.Remove(record + ".pending")
		}
		return errors.New("Параметры Steam изменились. Повтори настройку")
	}
	if e = writeAtomic(path, next); e != nil {
		return e
	}
	if !remove {
		if e = os.Rename(record+".pending", record); e != nil {
			if now, err := readSteam(path); err == nil && bytes.Equal(now, next) && closed() {
				_ = writeAtomic(path, before)
			}
			return e
		}
	}
	actual, e := readSteam(path)
	if e != nil || !bytes.Equal(actual, next) {
		return errors.New("Не удалось подтвердить запись параметров Steam")
	}
	if remove {
		return os.Remove(record)
	}
	return nil
}
func steamRecord(dir, id string) string { return filepath.Join(dir, "steam-"+id+".json") }
