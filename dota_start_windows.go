package main

import (
	"errors"
	"example.com/gachiduo/internal/dotakeys"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const runPath = `Software\Microsoft\Windows\CurrentVersion\Run`

func readWatcher() (watchValue, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runPath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return watchValue{}, nil
	}
	if err != nil {
		return watchValue{}, err
	}
	defer k.Close()
	var raw [8192]byte
	n, kind, err := k.GetValue("GachiDuo", raw[:])
	if errors.Is(err, registry.ErrNotExist) {
		return watchValue{}, nil
	}
	if errors.Is(err, registry.ErrShortBuffer) {
		return watchValue{present: true}, nil
	}
	if err != nil {
		return watchValue{}, err
	}
	if kind != registry.SZ {
		return watchValue{present: true}, nil
	}
	return parseWatchValue(raw[:n]), nil
}

func watcherEnabled(exe string) bool {
	v, err := readWatcher()
	return err == nil && v.owns(exe)
}

func launchWorker(exe string, arg string) error {
	c := exec.Command(exe, arg)
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}
func watchDota() error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	lock, e := windows.CreateMutex(nil, false, wide(`Local\MorphWheels-Watch-`+version))
	if lock != 0 {
		defer windows.CloseHandle(lock)
	}
	if e == windows.ERROR_ALREADY_EXISTS {
		return nil
	}
	if e != nil {
		return e
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	file := filepath.Join(root, "GachiDuo", "library.json")
	var previous uint32
	var cache launchCache
	var nextRefresh time.Time
	var active string
	defer func() {
		if !watcherEnabled(exe) || dotaClosed() {
			clearStages(file, "")
		}
	}()
	for watcherEnabled(exe) {
		// Stay available if the user cancels removal. A successful uninstall
		// deletes the Run entry and the normal loop condition ends the watcher.
		if launchBlocked() {
			time.Sleep(140 * time.Millisecond)
			continue
		}
		pid, known := dotaProcess()
		if known && pid == 0 {
			id := dotakeys.ActiveSteamUser()
			if previous != 0 || id != active || time.Now().After(nextRefresh) {
				active = id
				cache.prepare(file, id)
				nextRefresh = time.Now().Add(3 * time.Second)
			}
		} else if known && pid != previous {
			// Avoid decoding the sound library on a normal game launch.
			if id := dotakeys.ActiveSteamUser(); validSteamID.MatchString(id) {
				if _, err := os.Lstat(backupFile(filepath.Dir(file), id) + ".ready"); err == nil {
					if state := cache.load(file); state != nil && !usesBoundMic(state.lib.Options) {
						activateStage(file)
					}
				}
			}
		}
		if shouldJoin(&previous, pid, known, isStudioOnline) {
			if e := launchWorker(exe, "-join-dota"); e != nil {
				return e
			}
		}
		// Only a staged legacy voice configuration needs the fast scan.
		// Unknown state (including permission errors) keeps the previous cadence.
		legacy := false
		if known && pid == 0 && validSteamID.MatchString(active) {
			_, e := os.Lstat(backupFile(filepath.Dir(file), active) + ".ready")
			legacy = !os.IsNotExist(e)
		}
		time.Sleep(watcherInterval(pid, known, legacy))
	}
	return nil
}

func initMatchGate() *matchGate {
	g := new(matchGate)
	token, e := setupGSI(dotakeys.SteamRoots(), false)
	if e != nil {
		g.problem = "Ошибка GSI · " + e.Error()
	} else {
		g.token = token
	}
	return g
}
func launchDota() error {
	pid, ok := dotaProcess()
	if !ok {
		return fmt.Errorf("Не удалось проверить запуск Dota 2")
	}
	if pid != 0 {
		return nil
	}
	profile := dotakeys.ActiveSteamUser()
	if err := beforeLaunch(); err != nil {
		return err
	}
	if profile != dotakeys.ActiveSteamUser() {
		return fmt.Errorf("Сменился профиль Steam. Повтори запуск")
	}
	if t, e := steamTarget(); e == nil && profile == t.id {
		if b, e := readSteam(t.file); e == nil {
			if _, change, e := planFlag(b); e == nil && change.After == "" {
				return openSteam("steam://rungameid/570")
			}
		}
	}
	return openSteam("steam://run/570//-gamestateintegration/")
}
func (s *Studio) startGameSession(play, join bool) error {
	if s.gate == nil {
		return nil
	}
	var timeout time.Duration
	if play && s.gate.problem != "" {
		return fmt.Errorf("%s", s.gate.problem)
	}
	s.autoMic()
	if play {
		// Let the ordinary player check the installed endpoint before Steam opens the game.
		if err := s.waitForMic(); err != nil {
			if s.ctx.Err() != nil {
				return s.ctx.Err()
			}
			s.quadMessage.Store(err.Error())
			s.note("Запуск Dota без передачи фраз · " + err.Error())
		}
		if e := launchDota(); e != nil {
			return e
		}
		timeout = 3 * time.Minute
	} else if join {
		timeout = 20 * time.Second
	}
	probe := dotaProcess
	if s.keyPath == "" && installedClient() {
		probe = s.removalProbe
	}
	go s.followDota(probe, 800*time.Millisecond, timeout)
	s.startPolicyWatch()
	return nil
}
