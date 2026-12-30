package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"example.com/gachiduo/internal/dotakeys"
)

// The installer and the in-app checkbox share these paths. Never put the
// MorphWheels executable in Steam's launch command.
func nixState() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(dir) {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "morphwheels-nixos")
}
func launcher() (string, error) {
	exe := os.Getenv("GACHIDUO_LAUNCHER")
	if !filepath.IsAbs(exe) {
		p, e := os.Executable()
		if e != nil {
			return "", e
		}
		exe = p
	}
	stable := filepath.Join(nixState(), "current", "bin", "morphwheels")
	a, e := os.Stat(exe)
	if e != nil {
		return "", e
	}
	if b, e := os.Stat(stable); e == nil && os.SameFile(a, b) {
		exe = stable
	}
	if strings.ContainsAny(exe, "\n\r\t\"%$\\\x60") {
		return "", errors.New("Недопустимый путь автозапуска")
	}
	return exe, nil
}
func desktopEntry(exe string) string {
	return "[Desktop Entry]\nType=Application\nName=MorphWheels\nIcon=morphwheels\nExec=\"" + exe + "\" -background\nTerminal=false\n"
}
func hyprService(exe string) string {
	return "[Unit]\nDescription=MorphWheels for Hyprland\nPartOf=hyprland-session.target\nAfter=graphical-session-pre.target\n\n[Service]\nType=exec\nExecStart=\"" + exe + "\" -background\n\n[Install]\nWantedBy=hyprland-session.target\n"
}

type startupEntry struct {
	path, body string
	link       bool
}

func startupEntries(root, exe string) []startupEntry {
	unit := filepath.Join(root, "systemd/user")
	return []startupEntry{
		{filepath.Join(root, "autostart/io.gachiduo.WheelLab.desktop"), desktopEntry(exe), false},
		{filepath.Join(unit, "morphwheels.service"), hyprService(exe), false},
		{filepath.Join(unit, "hyprland-session.target.wants/morphwheels.service"), "../morphwheels.service", true},
	}
}
func (s startupEntry) current() (string, error) {
	st, e := os.Lstat(s.path)
	if os.IsNotExist(e) {
		return "", nil
	}
	if e != nil {
		return "", e
	}
	if s.link && st.Mode()&os.ModeSymlink != 0 {
		if v, e := os.Readlink(s.path); e == nil && v == s.body {
			return v, nil
		}
	} else if !s.link && st.Mode().IsRegular() && st.Size() < 8192 {
		b, e := os.ReadFile(s.path)
		if e != nil {
			return "", e
		}
		if string(b) == s.body {
			return s.body, nil
		}
		// Migrate an unmodified .desktop file created by earlier Nix releases.
		if strings.HasSuffix(s.path, ".desktop") {
			for _, line := range strings.Split(string(b), "\n") {
				target := strings.TrimSuffix(strings.TrimPrefix(line, "Exec=\""), "\" -background")
				if strings.HasPrefix(target, "/nix/store/") && strings.HasSuffix(target, "/bin/morphwheels") && string(b) == desktopEntry(target) {
					return string(b), nil
				}
			}
		}
	}
	return "", fmt.Errorf("Файл автозапуска уже изменён: %s", filepath.Base(s.path))
}
func (s startupEntry) put(body string) error {
	if body == "" {
		e := os.Remove(s.path)
		if os.IsNotExist(e) {
			return nil
		}
		return e
	}
	if !s.link {
		return writeAtomic(s.path, []byte(body))
	}
	if e := os.MkdirAll(filepath.Dir(s.path), 0700); e != nil {
		return e
	}
	return os.Symlink(body, s.path)
}
func setLoginFiles(entries []startupEntry, enable bool) error {
	before := make([]string, len(entries))
	var warnings []error
	for i, s := range entries {
		v, e := s.current()
		if e != nil {
			if enable {
				return e
			}
			warnings = append(warnings, e)
			continue
		}
		before[i] = v
	}
	var changed []int
	for i, s := range entries {
		desired := ""
		if enable {
			desired = s.body
		}
		if before[i] == desired {
			continue
		}
		v, e := s.current()
		if e == nil && v != before[i] {
			e = errors.New("Файл автозапуска изменился")
		}
		if e == nil {
			e = s.put(desired)
		}
		if e != nil {
			if !enable {
				warnings = append(warnings, e)
				continue
			}
			for j := len(changed) - 1; j >= 0; j-- {
				k := changed[j]
				if v, err := entries[k].current(); err == nil && v == entries[k].body {
					_ = entries[k].put(before[k])
				}
			}
			return e
		}
		changed = append(changed, i)
	}
	if len(changed) > 0 && os.Getenv("XDG_RUNTIME_DIR") != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		// Activation is at next login. An offline user manager will load the
		// files when it starts, without a daemon-reload now.
		_ = exec.CommandContext(ctx, "systemctl", "--user", "daemon-reload").Run()
	}
	return errors.Join(warnings...)
}
func loginEntries() ([]startupEntry, error) {
	root, e := os.UserConfigDir()
	if e != nil {
		return nil, e
	}
	exe, e := launcher()
	if e != nil {
		return nil, e
	}
	return startupEntries(root, exe), nil
}
func applyStartup(enable bool) (func() error, error) {
	if err := setStartup(enable); err != nil {
		return nil, err
	}
	return func() error { return setStartup(!enable) }, nil
}

func setStartup(enable bool) error {
	entries, e := loginEntries()
	if e != nil {
		return e
	}
	if e = setLoginFiles(entries, enable); e != nil {
		return e
	}
	// Remember an explicit opt-out across installer repairs.
	if enable {
		_ = os.Remove(filepath.Join(nixState(), "login-off"))
	} else {
		if e = writeAtomic(filepath.Join(nixState(), "login-off"), []byte("1\n")); e != nil {
			_ = setLoginFiles(entries, true)
			return e
		}
	}
	return nil
}
func loginSetup(apply bool) string {
	entries, e := loginEntries()
	if e != nil {
		return "blocked"
	}
	if _, e = os.Lstat(filepath.Join(nixState(), "login-off")); e == nil {
		return "off"
	}
	if apply && setLoginFiles(entries, true) != nil {
		return "blocked"
	}
	for _, s := range entries {
		if v, e := s.current(); e != nil || v != s.body {
			return "blocked"
		}
	}
	return "on"
}

// Only discover Dota players. Resolve the usual duplicate Steam symlinks
// before associating a rollback record with a particular Steam library.
type linuxPlayer struct{ dir, id, config string }

func (p linuxPlayer) record(state string) string {
	sum := sha256.Sum256([]byte(p.config))
	return filepath.Join(state, fmt.Sprintf("dota-%x-%s.json", sum[:12], p.id))
}
func steamPlayers(roots []string) []linuxPlayer {
	var all []linuxPlayer
	seen := map[string]bool{}
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			continue
		}
		root, e := filepath.EvalSymlinks(root)
		if e != nil || seen[root] {
			continue
		}
		seen[root] = true
		users := filepath.Join(root, "userdata")
		if st, e := os.Lstat(users); e != nil || !st.IsDir() {
			continue
		}
		dirs, _ := os.ReadDir(users)
		for _, d := range dirs {
			id := d.Name()
			n, e := strconv.ParseUint(id, 10, 32)
			if e != nil || n == 0 || !d.IsDir() || strconv.FormatUint(n, 10) != id {
				continue
			}
			base := filepath.Join(users, id)
			if st, e := os.Lstat(filepath.Join(base, "config")); e != nil || !st.IsDir() {
				continue
			}
			file := filepath.Join(base, "config", "localconfig.vdf")
			if st, e := os.Lstat(file); e != nil || !st.Mode().IsRegular() {
				continue
			}
			if st, e := os.Lstat(filepath.Join(base, "570")); e != nil || !st.IsDir() {
				continue
			}
			all = append(all, linuxPlayer{root, id, file})
		}
	}
	return all
}
func steamClosedAt(proc string) bool { return steamActivityAt(proc, "").idle() }
func steamClosed() bool              { return steamClosedAt("/proc") }

func steamSetup(players []linuxPlayer, state, selection string, apply bool, closed func() bool) string {
	if len(players) == 0 {
		return "missing"
	}
	var candidates []linuxPlayer
	for _, p := range players {
		if selection == "" || p.id == selection {
			candidates = append(candidates, p)
		}
	}
	if len(candidates) != 1 {
		return "multiple"
	}
	p := candidates[0]
	if apply && !closed() {
		return "busy"
	}
	before, e := readSteam(p.config)
	if e != nil {
		return "custom"
	}
	if apply && recoverFlag(p.config, p.record(state), before, closed) != nil {
		return "write"
	}
	next, _, e := planFlag(before)
	if e != nil {
		return "custom"
	}
	if !bytes.Equal(before, next) {
		if !apply {
			if !closed() {
				return "busy"
			}
			return "pending"
		}
		if e = updateFlag(p.config, p.record(state), false, closed); e != nil {
			if !closed() {
				return "busy"
			}
			return "write"
		}
	}
	if apply {
		if !closed() {
			return "busy"
		}
		if _, e = setupGSI([]string{p.dir}, false); e != nil {
			return "gsi"
		}
	} else {
		dir, err := dotaConfigDir([]string{p.dir})
		if err != nil {
			return "gsi"
		}
		file := filepath.Join(dir, gsiFile)
		if st, err := os.Lstat(file); err != nil || !st.Mode().IsRegular() || st.Size() > 4096 {
			return "gsi"
		}
		data, err := os.ReadFile(file)
		key := regexp.MustCompile("\\x22token\\x22 \\x22([a-f0-9]{48})\\x22").FindSubmatch(data)
		if err != nil || len(key) != 2 || string(data) != gsiConfig(string(key[1])) {
			return "gsi"
		}
	}
	return "on"
}

func nixConfigure(apply bool, selection string) error {
	fmt.Println("MW_LOGIN=" + loginSetup(apply))
	players := steamPlayers(dotakeys.SteamRoots())
	if len(players) > 1 {
		for _, p := range players {
			fmt.Println("MW_PROFILE=" + p.id)
		}
	}
	var result string
	if apply {
		result = configureWithSteam(players, nixState(), selection)
	} else {
		result = steamSetup(players, nixState(), selection, false, steamClosed)
	}
	fmt.Println("MW_STEAM=" + result)
	return nil
}
func undoFlags(players []linuxPlayer, state string, closed func() bool) error {
	for _, p := range players {
		record := p.record(state)
		if !hasFlagRecord(record) {
			continue
		}
		if !closed() {
			return errors.New("Выйди из Steam и Dota 2, затем повтори удаление.")
		}
		if err := updateFlag(p.config, record, true, closed); err != nil {
			if !closed() {
				return errors.New("Выйди из Steam и повтори удаление.")
			}
			fmt.Println("! Параметры Steam изменились или недоступны. Проверь их вручную.")
		} else {
			fmt.Println("Параметры Steam восстановлены.")
		}
	}
	return nil
}

// Called under the studio port lock, after the library preflight.
func nixRemove() error {
	if gameRunning() {
		return errors.New("Сначала закрой игру и MorphWheels")
	}
	if e := undoFlags(steamPlayers(dotakeys.SteamRoots()), nixState(), steamClosed); e != nil {
		return e
	}
	entries, e := loginEntries()
	if e != nil {
		return e
	}
	if e = setLoginFiles(entries, false); e != nil {
		fmt.Println("! Проверь изменённые файлы автозапуска.")
	}
	if _, e = setupGSI(dotakeys.SteamRoots(), true); e != nil {
		fmt.Println("! Не удалось проверить файл интеграции Dota 2.")
	}
	return nil
}
