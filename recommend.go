package main

import (
	"example.com/gachiduo/internal/dotakeys"
	"strings"
)

// Suggestions do not enable input. Only the wizard may commit them.
// An unmatched or ambiguous voice binding must never default to a mouse button.
type recommendation struct {
	TeamChat, AllChat, TeamPTT string
	CanSend, CanPTT            bool
}

func withDefaults(k dotakeys.Keys, o Preferences) dotakeys.Keys {
	if o.TeamKey != "" {
		k.TeamChat = o.TeamKey
	} else if k.TeamChat == "" && o.DefaultTeam {
		k.TeamChat = "ENTER"
	}
	if o.AllKey != "" {
		k.AllChat = o.AllKey
	} else if k.AllChat == "" && o.DefaultAll {
		k.AllChat = "SHIFT+ENTER"
	}
	if o.VoiceKey != "" {
		k.TeamPTT = o.VoiceKey
	}
	return k
}
func recommend(s *session, saved dotakeys.Keys) recommendation {
	o := s.lib.Options
	o.DefaultTeam = true
	o.DefaultAll = true
	k := withDefaults(saved, o)
	free := func(key string) bool {
		_, used := s.shortcuts[key]
		return validHot(key) && !used
	}
	chat := func(key string) bool {
		return free(key) && !strings.Contains(key, "MOUSE") && !strings.Contains(key, "CTRL+") && !strings.Contains(key, "ALT+")
	}
	return recommendation{
		TeamChat: k.TeamChat, AllChat: k.AllChat, TeamPTT: k.TeamPTT,
		CanSend: chat(k.TeamChat) && chat(k.AllChat) && k.TeamChat != k.AllChat,
		CanPTT:  free(k.TeamPTT) && !strings.Contains(k.TeamPTT, "+") && k.TeamPTT != k.PartyPTT && k.TeamPTT != k.TeamChat && k.TeamPTT != k.AllChat,
	}
}
