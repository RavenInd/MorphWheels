package main

import "time"

// A failed enumeration is never evidence of shutdown.
type gameCycle struct {
	pid    uint32
	misses int
}

func (c *gameCycle) observe(pid uint32, known bool) (started, ended bool) {
	if !known {
		c.misses = 0
		return
	}
	if pid != 0 {
		started = pid != c.pid
		c.pid = pid
		c.misses = 0
	} else if c.pid != 0 {
		c.misses++
		ended = c.misses >= 2
	}
	return
}

// Drop the prior process's GSI permission before publishing a PID change.
func (s *Studio) observeGame(pid uint32, known bool) {
	if s.gate != nil && (!known || pid == 0 || s.gamePID.Load() != pid) {
		s.gate.reset(time.Now())
	}
	if known {
		s.gamePID.Store(pid)
		s.game.Store(pid != 0)
	}
}
func (s *Studio) followDota(probe func() (uint32, bool), interval, timeout time.Duration) {
	var cycle gameCycle
	tick := time.NewTicker(interval)
	defer tick.Stop()
	start := time.Now()
	for {
		pid, known := probe()
		started, ended := cycle.observe(pid, known)
		s.observeGame(pid, known)
		if started {
			s.relay.Store(nil)
			go func() { s.detect(); s.refreshRelay() }()
		}
		expired := timeout > 0 && known && cycle.pid == 0 && time.Since(start) > timeout
		if (ended || expired) && !s.leaving() && !s.configuring.Load() {
			if _, err := s.requestExit(false); err == nil && s.exitMode.Load() == exitClosing {
				return
			}
		}
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Record a launch even when the editor was already open. A deliberate exit
// during the same game should not reopen MorphWheels.
func shouldJoin(previous *uint32, pid uint32, known bool, online func() bool) bool {
	if !known || pid == *previous {
		return false
	}
	*previous = pid
	return pid != 0 && !online()
}
