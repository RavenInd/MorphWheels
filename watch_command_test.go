package main

import (
	"encoding/binary"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestWatchCommandOwnership(t *testing.T) {
	exe := `C:\Users\Игрок 1\MorphWheels\0.22.0\MorphWheels.exe`
	encode := func(s string) []byte {
		var out []byte
		for _, v := range utf16.Encode([]rune(s + "\x00")) {
			out = binary.LittleEndian.AppendUint16(out, v)
		}
		return out
	}
	own := watchCommand(exe)
	for _, s := range []string{own, watchCommand(strings.ToLower(exe))} {
		if !parseWatchValue(encode(s)).owns(exe) {
			t.Fatal("missed watcher", s)
		}
	}
	for _, s := range []string{"", watchCommand(strings.Replace(exe, "0.22.0", "0.21.1", 1)), watchCommand("D" + exe[1:]), exe + " -watch-dota", own + " -custom", own + "\x00 -other", strings.Replace(own, "-watch-dota", "-window", 1), strings.Replace(own, "-watch-dota", "-WATCH-DOTA", 1)} {
		if parseWatchValue(encode(s)).owns(exe) {
			t.Fatal("would remove", s)
		}
	}
	raw := encode(own)
	for _, bad := range [][]byte{nil, raw[:len(raw)-1], raw[:len(raw)-2], append(raw, 0, 0)} {
		if parseWatchValue(bad).owns(exe) {
			t.Fatal("accepted malformed value")
		}
	}
}

func TestWatchChangeAndRollback(t *testing.T) {
	root := t.TempDir()
	owned := watchValue{true, filepath.Join(root, "0.22.0", "MorphWheels.exe")}
	old := watchValue{true, filepath.Join(root, "0.21.1", "MorphWheels.exe")}
	missing := watchValue{}
	custom := watchValue{present: true}
	foreign := watchValue{true, filepath.Join(root, "other", "0.21.1", "MorphWheels.exe")}
	for _, tc := range []struct {
		name     string
		before   watchValue
		enable   bool
		after    watchValue
		conflict bool
	}{
		{"install", missing, true, owned, false},
		{"upgrade", old, true, owned, false},
		{"repair", owned, true, owned, false},
		{"remove", owned, false, missing, false},
		{"keep-other-version", old, false, old, false},
		{"keep-custom", custom, false, custom, false},
		{"custom", custom, true, custom, true},
		{"other-directory", foreign, true, foreign, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, writes := tc.before, 0
			read := func() (watchValue, error) { return state, nil }
			write := func(v watchValue) error { state = v; writes++; return nil }
			undo, err := changeWatch(owned.path, tc.enable, read, write)
			if errors.Is(err, errWatchConflict) != tc.conflict || state != tc.after {
				t.Fatal(err, state)
			}
			if tc.before == tc.after {
				if writes != 0 || undo != nil {
					t.Fatal("unexpected write")
				}
				return
			}
			if undo == nil || undo() != nil || state != tc.before || writes != 2 {
				t.Fatal("rollback failed")
			}
			if undo() != nil || writes != 2 {
				t.Fatal("undo not idempotent")
			}
			undo, err = changeWatch(owned.path, tc.enable, read, write)
			if err != nil || undo == nil {
				t.Fatal("retry failed")
			}
			state = foreign
			if !errors.Is(undo(), errWatchConflict) || state != foreign || writes != 3 {
				t.Fatal("replaced concurrent edit")
			}
		})
	}
	readErr := errors.New("read failed")
	writeErr := errors.New("write failed")
	read := func() (watchValue, error) { return old, readErr }
	write := func(v watchValue) error { return writeErr }
	if undo, err := changeWatch(owned.path, true, read, write); undo != nil || err != readErr {
		t.Fatal("read error lost")
	}
	readErr = nil
	if undo, err := changeWatch(owned.path, true, read, write); undo != nil || err != writeErr {
		t.Fatal("write error lost")
	}
}
