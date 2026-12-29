package main

import (
	"errors"
	"strings"
	"unicode"

	"example.com/gachiduo/internal/dotakeys"
)

func safeChat(line string) bool {
	t := strings.TrimSpace(line)
	return t != "" && !strings.HasPrefix(t, "/") && !strings.ContainsAny(line, "\u2028\u2029") && strings.IndexFunc(line, unicode.IsControl) < 0
}

// The physical chat key must not start an overlay action on key-down.
func occupied(s *session, key string) bool {
	_, taken := s.shortcuts[key]
	return taken
}
func checkChat(s *session, key string, same bool) error {
	if !validHot(key) || same || occupied(s, key) || occupied(s, "ENTER") || strings.Contains(key, "CTRL+") || strings.Contains(key, "ALT+") || strings.Contains(key, "MOUSE") {
		return errors.New("Проверь клавиши чатов. Нужны разные кнопки без конфликтов с колёсами. Допускается Shift")
	}
	return nil
}
func validVoiceKey(s *session, key, party, team, all string) bool {
	return key != "" && validHot(key) && !strings.Contains(key, "+") && key != party && key != team && key != all && !occupied(s, key)
}
func checkBinds(s *session, k dotakeys.Keys) error {
	o := s.lib.Options
	// An unknown game binding disables only automatic voice input at runtime.
	if o.AutoPTT && k.TeamPTT != "" {
		key := k.TeamPTT
		if !validVoiceKey(s, key, k.PartyPTT, k.TeamChat, k.AllChat) {
			return errors.New("В «Клавиши Dota 2» выбери свободную кнопку командного PTT, например Mouse4 или Mouse5")
		}
	}
	if o.TextMode == "send" {
		for _, r := range s.wheels() {
			if !r.Enabled || r.Kind == "sound" {
				continue
			}
			key := k.TeamChat
			if r.Kind == "all" {
				key = k.AllChat
			}
			if err := checkChat(s, key, k.TeamChat == k.AllChat); err != nil {
				return err
			}
		}
	}
	return nil
}
