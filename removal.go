package main

import (
	"errors"
	"time"

	"example.com/gachiduo/internal/bundle"
)

// Never assume shutdown just because a fixed grace period elapsed. Two quiet
// observations also cover the gap between a launcher and its child.
func waitForExit(idle func() bool, timeout, interval time.Duration) error {
	return waitForQuiet(func() (bool, error) { return idle(), nil }, timeout, interval)
}

func waitForQuiet(check func() (bool, error), timeout, interval time.Duration) error {
	deadline := time.Now().Add(timeout)
	quiet := false
	for {
		idle, err := check()
		if err != nil {
			return err
		}
		if idle {
			if quiet {
				return nil
			}
			quiet = true
		} else {
			quiet = false
		}
		if !time.Now().Before(deadline) {
			return errors.New("MorphWheels ещё занят. Заверши открытую настройку микрофона или закрой приложение через трей и повтори попытку")
		}
		time.Sleep(interval)
	}
}

func (s *Studio) exitForRemoval(pid uint32, known, requested bool) {
	if requested && known && pid == 0 && !s.leaving() {
		_, _ = s.requestExit(false)
	}
}

// D11 and D12 have the normal WM_CLOSE handler but predate the D13
// shutdown signal. Retry while configuration may temporarily block exit.
func waitForUpdateExit(plan updatePlan, gameClosed, idle func() bool, closeLegacy func(), timeout, interval time.Duration) error {
	if !plan.installed {
		return nil
	}
	legacy := bundle.LegacyShutdown(plan.replace)
	return waitForQuiet(func() (bool, error) {
		if !gameClosed() {
			return false, errors.New("Закрой Dota 2 перед обновлением")
		}
		if idle() {
			return true, nil
		}
		if legacy {
			closeLegacy()
		}
		return false, nil
	}, timeout, interval)
}
