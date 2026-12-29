// Package dotakeys reads only the user's saved Dota key bindings.
// It never runs commands or follows KeyValues includes.
package dotakeys

import (
	"bytes"
	"errors"
	"strings"
	"unicode/utf8"
)

const maxBytes = 4 << 20

var invalid = errors.New("invalid or unsupported Dota KeyValues")

type Keys struct {
	TeamPTT, PartyPTT, TeamChat, AllChat string
	Conflicts                            []string
}

type token struct {
	value string
	brace byte
}
type reader struct {
	data   []byte
	tokens int
}

func (r *reader) next() (token, bool, error) {
	for {
		r.data = bytes.TrimLeft(r.data, " \t\r\n")
		if len(r.data) == 0 {
			return token{}, false, nil
		}
		if !bytes.HasPrefix(r.data, []byte("//")) {
			break
		}
		_, rest, _ := bytes.Cut(r.data, []byte("\n"))
		r.data = rest
	}
	r.tokens++
	if r.tokens > 250000 {
		return token{}, false, invalid
	}
	s := r.data
	switch s[0] {
	case '{', '}':
		r.data = s[1:]
		return token{brace: s[0]}, true, nil
	case '"':
		// Valve KeyValues stores the backslash key as a literal character.
		end := bytes.IndexByte(s[1:], '"')
		if end < 0 {
			return token{}, false, invalid
		}
		r.data = s[end+2:]
		return token{value: string(s[1 : 1+end])}, true, nil
	default:
		n := bytes.IndexAny(s, " \t\r\n{}\"")
		if n < 0 {
			n = len(s)
		}
		r.data = s[n:]
		return token{value: string(s[:n])}, true, nil
	}
}

type fields map[string]string

func (r *reader) block(depth int, name string, visit func(string, fields)) error {
	if depth > 40 {
		return invalid
	}
	var f fields
	for {
		k, ok, e := r.next()
		if e != nil {
			return e
		}
		if !ok {
			if depth == 0 {
				return nil
			}
			return invalid
		}
		if k.brace == '}' && depth > 0 {
			if f != nil {
				visit(name, f)
			}
			return nil
		}
		if k.brace != 0 {
			return invalid
		}
		v, ok, e := r.next()
		if !ok || e != nil || v.brace == '}' {
			return invalid
		}
		if v.brace == '{' {
			if e := r.block(depth+1, k.value, visit); e != nil {
				return e
			}
			continue
		}
		key := strings.ToLower(k.value)
		switch key {
		case "key", "key2", "modifier", "modifier2", "name", "action", "dependency", "dependencytext":
			if f == nil {
				f = fields{}
			}
			f[key] = v.value
		}
	}
}

func keyName(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) > 40 || s == "NONE" || s == "UNBOUND" || s == "KEY_NONE" || s == "INVALID" {
		return ""
	}
	for _, c := range s {
		if c < '!' || c > '~' {
			return ""
		}
	}
	return s
}
func chord(k, mod string) string {
	k = keyName(k)
	m := keyName(mod)
	if k == "" {
		return ""
	}
	if m != "" && m != "0" {
		switch m {
		case "CTRL", "ALT", "SHIFT", "CONTROL", "LALT", "RALT", "LSHIFT", "RSHIFT", "LCTRL", "RCTRL":
			return m + "+" + k
		default:
			return ""
		}
	}
	return k
}

type candidates []string

func (c *candidates) add(s string) {
	if s == "" {
		return
	}
	for _, v := range *c {
		if v == s {
			return
		}
	}
	*c = append(*c, s)
}
func (c candidates) single() string {
	if len(c) == 1 {
		return c[0]
	}
	return ""
}

func Parse(b []byte) (Keys, error) {
	if len(b) > maxBytes || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return Keys{}, invalid
	}
	r := reader{data: bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})}
	var team, legacy, party, chat, global, altChat, altGlobal candidates
	var keys Keys
	var hasTeam, linked bool
	seen := false
	err := r.block(0, "", func(section string, f fields) {
		name := strings.ToLower(f["name"])
		if name == "" {
			name = strings.ToLower(section)
		}
		action := strings.ToLower(strings.TrimSpace(f["action"]))
		key := chord(f["key"], f["modifier"])
		if key == "" && f["key"] == "" {
			key = chord(f["key2"], f["modifier2"])
		}
		if _, ok := f["key"]; ok {
			seen = true
		}
		if action != "" {
			seen = true
		}
		switch name {
		case "chatvoiceteam":
			hasTeam = true
			team.add(key)
		case "chatvoiceparty":
			party.add(key)
		case "chatvoice":
			legacy.add(key)
		case "chatteam":
			chat.add(key)
		case "chatteam2":
			altChat.add(key)
		case "chatglobal":
			if strings.EqualFold(f["dependency"], "ChatTeam") && strings.EqualFold(strings.TrimRight(f["dependencytext"], "-+"), "SHIFT") {
				linked = true
				if f["modifier"] == "" {
					key = chord(f["key"], "SHIFT")
				}
			}
			global.add(key)
		case "chatglobal2":
			altGlobal.add(key)
		default:
			switch action {
			case "+voicerecord", "+iv_voicerecord":
				legacy.add(key)
			case "+voicerecord_party", "+iv_voicerecord_party":
				party.add(key)
			}
		}
		for _, v := range []string{keyName(f["key"]), keyName(f["key2"])} {
			if v == "F8" || v == "F10" || v == "F11" {
				keyLabel := keyName(name)
				if keyLabel == "" {
					keyLabel = "DOTA"
				}
				conflict := v + " / " + keyLabel
				if len(keys.Conflicts) < 15 {
					keys.Conflicts = append(keys.Conflicts, conflict)
				}
			}
		}
	})
	if err != nil || !seen {
		return Keys{}, invalid
	}
	if !hasTeam {
		team = legacy
	}
	if len(chat) == 0 {
		chat = altChat
	}
	if linked && len(global) == 0 && len(chat) == 1 && !strings.Contains(chat[0], "+") {
		global.add("SHIFT+" + chat[0])
	}
	if len(global) == 0 {
		global = altGlobal
	}
	keys.TeamPTT = team.single()
	keys.PartyPTT = party.single()
	keys.TeamChat = chat.single()
	keys.AllChat = global.single()
	return keys, nil
}

// ValidConfig checks the existing KeyValues structure before any local edit.
func ValidConfig(data []byte) bool {
	r := reader{data: bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})}
	return len(data) > 0 && r.block(0, "", func(string, fields) {}) == nil
}
