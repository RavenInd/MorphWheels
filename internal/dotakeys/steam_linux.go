package dotakeys

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

const steamID64Base = 76561197960265728

func SteamRoots() []string { v, _ := steam(); return v }
func steam() ([]string, string) {
	home, e := os.UserHomeDir()
	if e != nil {
		return nil, ""
	}
	roots := []string{
		filepath.Join(home, ".steam/steam"),
		filepath.Join(home, ".local/share/Steam"),
		filepath.Join(home, ".var/app/com.valvesoftware.Steam/.local/share/Steam"),
	}
	return roots, activeLoginUser(roots)
}

func activeLoginUser(roots []string) string {
	var seen []os.FileInfo
	var recent, auto candidates
	for _, base := range roots {
		if !filepath.IsAbs(base) {
			continue
		}
		path := filepath.Join(base, "config", "loginusers.vdf")
		info, e := os.Stat(path)
		if e != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
			continue
		}
		dup := false
		for _, prev := range seen {
			if os.SameFile(prev, info) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		seen = append(seen, info)
		f, e := os.Open(path)
		if e != nil {
			continue
		}
		data, e := io.ReadAll(io.LimitReader(f, maxBytes+1))
		f.Close()
		if e != nil || len(data) > maxBytes {
			continue
		}
		r, a := parseLoginUsers(data)
		for _, id := range r {
			recent.add(id)
		}
		for _, id := range a {
			auto.add(id)
		}
	}
	if len(recent) > 0 {
		return recent.single()
	}
	return auto.single()
}

// parseLoginUsers extracts only MostRecent / AutoLogin flags mapped to 32-bit
// Steam account IDs, ignoring account names, persona names, and credentials.
func parseLoginUsers(b []byte) (recent, auto []string) {
	if len(b) > maxBytes || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, nil
	}
	r := reader{data: bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})}
	var walk func(depth int, section string, inUsers bool) error
	walk = func(depth int, section string, inUsers bool) error {
		if depth > 16 {
			return invalid
		}
		var isRecent, isAuto bool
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
				if depth == 2 && inUsers && (isRecent || isAuto) {
					if sid, err := strconv.ParseUint(section, 10, 64); err == nil && sid > steamID64Base && sid-steamID64Base <= 0xffffffff {
						id := strconv.FormatUint(sid-steamID64Base, 10)
						if isRecent {
							recent = append(recent, id)
						}
						if isAuto {
							auto = append(auto, id)
						}
					}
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
				nextInUsers := inUsers || (depth == 0 && strings.EqualFold(k.value, "users"))
				if e := walk(depth+1, k.value, nextInUsers); e != nil {
					return e
				}
				continue
			}
			if depth == 2 && inUsers {
				switch strings.ToLower(k.value) {
				case "mostrecent":
					isRecent = strings.TrimSpace(v.value) == "1"
				case "autologin":
					isAuto = strings.TrimSpace(v.value) == "1"
				}
			}
		}
	}
	if walk(0, "", false) != nil {
		return nil, nil
	}
	return recent, auto
}
