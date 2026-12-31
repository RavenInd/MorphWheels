package main

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"example.com/gachiduo/internal/audio"
)

// Shared endpoint check for the manual command and the opt-in Dota bridge.
var restartDefaults func(string) bool

func restartText(target audio.Endpoint, list []audio.Endpoint) string {
	n := target.Name
	if target.ID == "" || n == "" || !utf8.ValidString(n) || utf8.RuneCountInString(n) > 200 || strings.TrimSpace(n) != n || strings.HasPrefix(n, "#") || strings.ContainsAny(n, "\"\\;/\r\n`$%|") {
		return ""
	}
	for _, r := range n {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) || r == utf8.RuneError {
			return ""
		}
	}
	found := false
	for _, d := range list {
		if !d.Input || !strings.EqualFold(d.Name, n) {
			continue
		}
		if found || d.Name != n || !strings.EqualFold(d.ID, target.ID) {
			return ""
		}
		found = true
	}
	if !found {
		return ""
	}
	return `voice_device_override "` + n + `"`
}
func (s *Studio) restartCommand() string {
	q := s.quad.Load()
	if s.policyBusy.Load() || q == nil || s.webOnly || restartDefaults == nil || s.discordStatus() != discordRestartWatch {
		return ""
	}
	d := q.input.Load()
	if d == nil || !restartDefaults(d.ID) {
		return ""
	}
	list, err := audio.List()
	if err != nil || s.quad.Load() != q || q.input.Load() != d || s.discordStatus() != discordRestartWatch {
		return ""
	}
	return restartText(*d, list)
}
