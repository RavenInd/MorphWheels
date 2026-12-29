package dotakeys

import (
	"os"
	"path/filepath"
)

func SteamRoots() []string { v, _ := steam(); return v }
func steam() ([]string, string) {
	home, e := os.UserHomeDir()
	if e != nil {
		return nil, ""
	}
	return []string{filepath.Join(home, ".steam/steam"), filepath.Join(home, ".local/share/Steam"), filepath.Join(home, ".var/app/com.valvesoftware.Steam/.local/share/Steam")}, ""
}
