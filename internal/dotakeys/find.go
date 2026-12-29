package dotakeys

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
)

const FileName = "dotakeys_personal.lst"

var missing = errors.New("no Dota hotkey file found for this profile")
var ambiguous = errors.New("multiple Dota profiles found; start Steam with your profile and retry")

// Steam app 570 stores the per-user binding list in the Steam client tree.
// Avoid unrelated user data, game folders and login credentials.
func locate(roots []string, active string) (string, error) {
	var found string
	for _, base := range roots {
		if base == "" || !filepath.IsAbs(base) {
			continue
		}
		dir := filepath.Join(base, "userdata")
		var ids []string
		if active != "" {
			ids = []string{active}
		} else {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, d := range entries {
				if d.IsDir() {
					ids = append(ids, d.Name())
				}
			}
		}
		for _, id := range ids {
			n, err := strconv.ParseUint(id, 10, 32)
			if err != nil || n == 0 {
				continue
			}
			file := filepath.Join(dir, id, "570", "remote", "cfg", FileName)
			info, e := os.Lstat(file)
			if e != nil || !info.Mode().IsRegular() {
				continue
			}
			if found != "" {
				old, err := os.Stat(found)
				if err == nil && os.SameFile(info, old) {
					continue
				}
				return "", ambiguous
			}
			found = file
		}
	}
	if found == "" {
		return "", missing
	}
	return found, nil
}
func read(path string) (Keys, error) {
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() > maxBytes {
		return Keys{}, errors.New("cannot read regular Dota key file (limit 4 MiB)")
	}
	f, e := os.Open(path)
	if e != nil {
		return Keys{}, errors.New("Dota key file inaccessible")
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if e != nil {
		return Keys{}, errors.New("Dota key file read error")
	}
	return Parse(data)
}

func Detect(path string) (Keys, error) {
	if path == "" {
		roots, active := steam()
		p, e := locate(roots, active)
		if e != nil {
			return Keys{}, e
		}
		path = p
	}
	return read(path)
}
func show(v string) string {
	if v == "" {
		return "unknown / unbound"
	}
	return v
}
func Report(out io.Writer, keys Keys, err error) {
	if err != nil {
		fmt.Fprintf(out, "[DOTA KEYS] %v. Use Check-Keys.cmd or -dota-keys <file>.\n", err)
		return
	}
	fmt.Fprintln(out, "[DOTA KEYS] Saved bindings (read only)")
	fmt.Fprintf(out, "[PTT TEAM]  %s\n[PTT PARTY] %s\n[CHAT TEAM] %s\n[CHAT ALL]  %s\n", show(keys.TeamPTT), show(keys.PartyPTT), show(keys.TeamChat), show(keys.AllChat))
	if keys.TeamPTT != "" && keys.TeamPTT == keys.PartyPTT {
		fmt.Fprintln(out, "[CHECK] Team and party share the same voice key. Verify in Dota.")
	}
	for _, c := range keys.Conflicts {
		fmt.Fprintln(out, "[CHECK] Possible wheel shortcut conflict:", c)
	}
}
func (k Keys) Hint(channel string) string {
	switch channel {
	case "voice":
		if k.TeamPTT != "" && k.TeamPTT == k.PartyPTT {
			return "Проверь PTT в Dota"
		}
		if k.TeamPTT != "" {
			return "PTT команды · " + k.TeamPTT
		}
		return "PTT · проверь в Dota"
	case "team":
		if k.TeamChat != "" {
			return "Чат · " + k.TeamChat
		}
	case "all":
		if k.AllChat != "" {
			return "Чат · " + k.AllChat
		}
	}
	return ""
}

// LocalConfig returns only the signed-in Steam account. Reading legacy
// shortcuts may guess a sole account, but editing its preferences must not.
func LocalConfig() (string, string, error) {
	_, id := steam()
	return ProfileConfig(id)
}

// ProfileConfig is for restoring a specific profile previously verified in
// this process, even if Steam is signed out by the time the game exits.
func ProfileConfig(id string) (string, string, error) {
	roots, _ := steam()
	n, e := strconv.ParseUint(id, 10, 32)
	if e != nil || n == 0 {
		return "", "", errors.New("Войди в нужный аккаунт Steam и оставь клиент открытым")
	}
	var dir string
	for _, base := range roots {
		if !filepath.IsAbs(base) {
			continue
		}
		path := base
		ok := true
		for _, part := range []string{"userdata", id, "570", "local", "cfg"} {
			path = filepath.Join(path, part)
			info, err := os.Lstat(path)
			if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if dir != "" && dir != path {
			a, ea := os.Stat(dir)
			b, eb := os.Stat(path)
			if ea != nil || eb != nil || !os.SameFile(a, b) {
				return "", "", ambiguous
			}
		}
		dir = path
	}
	if dir == "" {
		return "", "", errors.New("Конфиг активного профиля не найден. Запусти Dota 2 и выйди из игры")
	}
	return dir, id, nil
}
