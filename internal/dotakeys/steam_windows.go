package dotakeys

import (
	"golang.org/x/sys/windows/registry"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func steam() ([]string, string) {
	var roots []string
	add := func(path string) {
		path = filepath.Clean(path)
		if !filepath.IsAbs(path) || strings.HasPrefix(path, `\\`) {
			return
		}
		for _, r := range roots {
			if strings.EqualFold(path, r) {
				return
			}
		}
		roots = append(roots, path)
	}
	var active string
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam\ActiveProcess`, registry.QUERY_VALUE); err == nil {
		if id, _, e := k.GetIntegerValue("ActiveUser"); e == nil && id > 0 && id <= 0xffffffff {
			active = strconv.FormatUint(id, 10)
		}
		k.Close()
	}
	for _, item := range []struct {
		h     registry.Key
		view  uint32
		field string
	}{
		{registry.CURRENT_USER, 0, "SteamPath"},
		{registry.LOCAL_MACHINE, registry.WOW64_32KEY, "InstallPath"},
		{registry.LOCAL_MACHINE, registry.WOW64_64KEY, "InstallPath"},
	} {
		if k, err := registry.OpenKey(item.h, `Software\Valve\Steam`, registry.QUERY_VALUE|item.view); err == nil {
			if path, _, e := k.GetStringValue(item.field); e == nil {
				add(path)
			}
			k.Close()
		}
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if path := os.Getenv(env); path != "" {
			add(filepath.Join(path, "Steam"))
		}
	}
	return roots, active
}

func SteamRoots() []string    { roots, _ := steam(); return roots }
func ActiveSteamUser() string { _, id := steam(); return id }
