package main

import (
	"errors"
	"time"
)

// Never assume shutdown just because a fixed grace period elapsed. Two quiet
// observations also cover the gap between a launcher and its child.
func waitForExit(idle func() bool, timeout, interval time.Duration) error {
	deadline := time.Now().Add(timeout)
	quiet := false
	for {
		if idle() {
			if quiet {
				return nil
			}
			quiet = true
		} else {
			quiet = false
		}
		if !time.Now().Before(deadline) {
			return errors.New("MorphWheels ещё занят. Заверши открытую настройку микрофона или закрой приложение через трей и повтори удаление")
		}
		time.Sleep(interval)
	}
}

func (s *Studio) exitForRemoval(pid uint32, known, requested bool) {
	if requested && known && pid == 0 && !s.leaving() {
		_, _ = s.requestExit(false)
	}
}
