package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Only an identified client for this user and the selected Steam installation
// may be asked to exit. A helper, an unrelated Steam root or a game by itself
// is never sufficient evidence. Do not inspect command lines or environments.
type steamActivity struct {
	pid                   string
	helper, game, unknown bool
}

func (a steamActivity) idle() bool       { return !a.unknown && !a.helper && !a.game && a.pid == "" }
func (a steamActivity) clientGone() bool { return !a.unknown && !a.helper && a.pid == "" }

func inSteamGame(path string) bool {
	path = strings.ToLower(path)
	if strings.Contains(path, "/steamapps/compatdata/") {
		return true
	}
	_, tail, ok := strings.Cut(path, "/steamapps/common/")
	if !ok || tail == "" {
		return false
	}
	// Steam also installs its own shared runtimes below steamapps/common.
	for _, p := range []string{"steamlinuxruntime", "steamworks shared", "steam controller configs"} {
		if strings.HasPrefix(tail, p) {
			return false
		}
	}
	return true
}
func clientAt(root, dir string) bool {
	actual, e := os.Stat(filepath.Join(dir, "exe"))
	if e != nil {
		return false
	}
	for _, bin := range []string{"ubuntu12_32/steam", "ubuntu12_64/steam", "linux64/steam", "steam"} {
		if st, e := os.Stat(filepath.Join(root, bin)); e == nil && st.Mode().IsRegular() && os.SameFile(actual, st) {
			return true
		}
	}
	return false
}
func steamActivityAt(proc, root string) steamActivity {
	var a steamActivity
	ds, e := os.ReadDir(proc)
	if e != nil {
		return steamActivity{unknown: true}
	}
	for _, d := range ds {
		if !d.IsDir() || d.Name()[0] < '0' || d.Name()[0] > '9' {
			continue
		}
		dir := filepath.Join(proc, d.Name())
		info, err := d.Info()
		if err != nil {
			if !os.IsNotExist(err) {
				a.unknown = true
			}
			continue
		}
		if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, "comm"))
		if err != nil {
			if !os.IsNotExist(err) {
				a.unknown = true
			}
			continue
		}
		comm := strings.ToLower(strings.TrimSpace(string(b)))
		switch comm {
		case "steam", "steam.sh", "steam-native", "steam.exe", "steamwebhelper", "dota2", "dota2.exe", "steam-launch-wr", "reaper":
			// An unreaped process has no code or open configuration file left.
			if status, e := os.ReadFile(filepath.Join(dir, "stat")); e == nil {
				s := string(status)
				if i := strings.LastIndex(s, ") "); i >= 0 && strings.HasPrefix(s[i+2:], "Z ") {
					continue
				}
			}
			switch comm {
			case "steam":
				if a.pid != "" || (root != "" && !clientAt(root, dir)) {
					a.unknown = true
				}
				a.pid = d.Name()
			case "dota2", "dota2.exe", "steam-launch-wr", "reaper":
				a.game = true
			case "steam.exe":
				a.unknown = true
			default:
				a.helper = true
			}
		default:
			if root == "" {
				continue
			}
			for _, name := range []string{"exe", "cwd"} {
				path, e := os.Readlink(filepath.Join(dir, name))
				if e == nil && inSteamGame(path) {
					a.game = true
					break
				}
			}
		}
	}
	return a
}

// Resolve only the system launchers. The client binary inside the runtime
// is for identity checks, never for starting Steam with a guessed environment.
type steamLauncher struct {
	path string
	args []string
}

func findSteamLauncher(root string) (steamLauncher, error) {
	name := "steam"
	var args []string
	home, err := os.UserHomeDir()
	if err != nil {
		return steamLauncher{}, err
	}
	flat, err := filepath.EvalSymlinks(filepath.Join(home, ".var/app/com.valvesoftware.Steam/.local/share/Steam"))
	if err == nil && flat == root {
		name = "flatpak"
		args = []string{"run", "com.valvesoftware.Steam"}
	}
	path, e := exec.LookPath(name)
	if e != nil || !filepath.IsAbs(path) {
		return steamLauncher{}, fmt.Errorf("Не найден %s", name)
	}
	return steamLauncher{path, args}, nil
}
func (l steamLauncher) start(shutdown bool) error {
	args := append([]string{}, l.args...)
	if shutdown {
		args = append(args, "-shutdown")
	}
	cmd := exec.Command(l.path, args...)
	// The client must outlive setup and must not retain the progress pipe.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Dir = os.Getenv("HOME")
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GACHIDUO_LAUNCHER=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

type steamCycle struct {
	observe                                 func() steamActivity
	start                                   func(bool) error
	progress                                func(string)
	interval, quiet, timeout, launchTimeout time.Duration
}

func (c steamCycle) reopen() {
	// If the user has already restarted Steam, never start a second copy.
	a := c.observe()
	if a.pid != "" && !a.unknown {
		c.progress("restored")
		return
	}
	if !a.clientGone() {
		c.progress("unverified")
		return
	}
	c.progress("opening")
	if err := c.start(false); err != nil {
		c.progress("failed")
		return
	}
	deadline := time.Now().Add(c.launchTimeout)
	for time.Now().Before(deadline) {
		a = c.observe()
		if !a.unknown && a.pid != "" {
			c.progress("restored")
			return
		}
		time.Sleep(c.interval)
	}
	c.progress("unverified")
}
func (c steamCycle) run(apply func() string) string {
	first := c.observe()
	if first.game {
		return "game"
	}
	if first.idle() {
		return apply()
	}
	if first.unknown || first.pid == "" {
		return "busy"
	}
	c.progress("closing")
	now := c.observe()
	if now.game {
		return "game"
	}
	if now.unknown || now.pid != first.pid {
		return "busy"
	}
	if err := c.start(true); err != nil {
		return "manual"
	}
	// A normal refusal, a hung client and a still-running game must not lead
	// to a forced shutdown or an edit to a live Steam configuration.
	deadline := time.Now().Add(c.timeout)
	var since time.Time
	for {
		time.Sleep(c.interval)
		a := c.observe()
		if a.clientGone() {
			if since.IsZero() {
				since = time.Now()
			}
			if time.Since(since) >= c.quiet {
				defer c.reopen()
				if a.game {
					return "game"
				}
				c.progress("editing")
				return apply()
			}
		} else {
			since = time.Time{}
			if a.pid != "" && a.pid != first.pid {
				return "busy"
			}
		}
		if time.Now().After(deadline) {
			if a.clientGone() {
				c.reopen()
			}
			return "timeout"
		}
	}
}
func configureWithSteam(players []linuxPlayer, state, selection string) string {
	// This dry run never writes or stops Steam. In particular we do not
	// interrupt it for missing/ambiguous accounts, wrappers or an existing flag.
	status := steamSetup(players, state, selection, false, steamClosed)
	if status != "pending" && status != "busy" && status != "gsi" {
		return status
	}
	var player linuxPlayer
	for _, p := range players {
		if selection == "" || selection == p.id {
			player = p
			break
		}
	}
	if player.config == "" {
		return "missing"
	}
	apply := func() string { return steamSetup([]linuxPlayer{player}, state, player.id, true, steamClosed) }
	if status == "gsi" {
		// The launch flag is already set. Only the separate Dota file is missing.
		if gameRunning() {
			return "game"
		}
		if _, err := setupGSI([]string{player.dir}, false); err != nil {
			return "gsi"
		}
		return "on"
	}
	observe := func() steamActivity { return steamActivityAt("/proc", player.dir) }
	a := observe()
	if a.game {
		return "game"
	}
	if a.idle() {
		return apply()
	}
	if a.unknown || a.pid == "" {
		return "busy"
	}
	launcher, e := findSteamLauncher(player.dir)
	if e != nil {
		return "manual"
	}
	cycle := steamCycle{observe: observe, start: launcher.start, progress: func(s string) { fmt.Println("MW_SESSION=" + s) },
		interval: 250 * time.Millisecond, quiet: time.Second, timeout: 40 * time.Second, launchTimeout: 12 * time.Second}
	return cycle.run(apply)
}
