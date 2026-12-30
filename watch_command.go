package main

import (
	"encoding/binary"
	"strings"
	"unicode/utf16"
)

func watchCommand(exe string) string { return `"` + exe + `" -watch-dota` }

// Run is shared by every installation. Compare the entire REG_SZ including
// its terminator. A decoded Windows string can hide data after the first NUL.
func ownsWatchCommand(exe string, raw []byte) bool {
	if exe == "" || len(raw) < 2 || len(raw)%2 != 0 || binary.LittleEndian.Uint16(raw[len(raw)-2:]) != 0 {
		return false
	}
	units := make([]uint16, len(raw)/2-1)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(raw[2*i:])
	}
	value := string(utf16.Decode(units))
	path, ok := strings.CutSuffix(value, `" -watch-dota`)
	return ok && strings.HasPrefix(path, `"`) && strings.EqualFold(path[1:], exe)
}
