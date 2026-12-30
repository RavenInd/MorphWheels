package main

import (
	"encoding/binary"
	"errors"
	"slices"
	"strings"
	"unicode/utf16"
)

func watchCommand(exe string) string { return `"` + exe + `" -watch-dota` }

// An existing value with an empty path is foreign or malformed. It must
// never be treated as a free slot, even if the Windows string starts with NUL.
type watchValue struct {
	present bool
	path    string
}

func parseWatchValue(raw []byte) watchValue {
	foreign := watchValue{present: true}
	if len(raw) < 2 || len(raw)%2 != 0 || binary.LittleEndian.Uint16(raw[len(raw)-2:]) != 0 {
		return foreign
	}
	units := make([]uint16, len(raw)/2-1)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(raw[2*i:])
	}
	runes := utf16.Decode(units)
	if !slices.Equal(units, utf16.Encode(runes)) {
		return foreign
	}
	s, ok := strings.CutPrefix(string(runes), `"`)
	path, end := strings.CutSuffix(s, `" -watch-dota`)
	if !ok || !end || strings.ContainsAny(path, "\x00\"") {
		return foreign
	}
	return watchValue{true, path}
}

func (v watchValue) owns(exe string) bool {
	return v.present && exe != "" && strings.EqualFold(exe, v.path)
}

var errWatchConflict = errors.New("Запись автозапуска GachiDuo занята или изменилась. Проверь автозапуск в Windows")

// An explicit upgrade may redirect an older versioned installation. Removal
// may touch only this exact executable. Re-read before undoing a failed save.
func changeWatch(exe string, enable bool, read func() (watchValue, error), write func(watchValue) error) (func() error, error) {
	before, err := read()
	if err != nil {
		return nil, err
	}
	if before.owns(exe) == enable {
		return nil, nil
	}
	if enable && before.present && (!ownShortcut(exe, "", exe, "") || !ownShortcut(exe, "", before.path, "")) {
		return nil, errWatchConflict
	}
	after := watchValue{}
	if enable {
		after = watchValue{true, exe}
	}
	if err = write(after); err != nil {
		return nil, err
	}
	return func() error {
		now, err := read()
		if err != nil || now == before {
			return err
		}
		if now != after {
			return errWatchConflict
		}
		return write(before)
	}, nil
}
