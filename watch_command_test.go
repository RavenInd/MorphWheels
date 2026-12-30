package main

import (
	"encoding/binary"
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
		if !ownsWatchCommand(exe, encode(s)) {
			t.Fatal("missed watcher", s)
		}
	}
	for _, s := range []string{"", watchCommand(strings.Replace(exe, "0.22.0", "0.21.1", 1)), watchCommand("D" + exe[1:]), exe + " -watch-dota", own + " -custom", own + "\x00 -other", strings.Replace(own, "-watch-dota", "-window", 1), strings.Replace(own, "-watch-dota", "-WATCH-DOTA", 1)} {
		if ownsWatchCommand(exe, encode(s)) {
			t.Fatal("would remove", s)
		}
	}
	raw := encode(own)
	for _, bad := range [][]byte{nil, raw[:len(raw)-1], raw[:len(raw)-2], append(raw, 0, 0)} {
		if ownsWatchCommand(exe, bad) {
			t.Fatal("accepted malformed value")
		}
	}
}
