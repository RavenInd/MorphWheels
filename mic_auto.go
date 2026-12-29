package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"example.com/gachiduo/internal/audio"
)

// A saved WASAPI output predates the microphone installer. Only a verified
// registration for this account may supersede it. Never replace an explicit
// manual session, disabled PTT, direct driver or PipeWire route.
func micAutoEnabled(o Preferences) bool {
	return !o.ManualSession && o.AutoPTT && !o.Direct && !o.Virtual
}

func usesBoundMic(o Preferences) bool {
	return micAutoEnabled(o) && configuredMic() != ""
}

func wantsMic(o Preferences) bool {
	if o.Output != "" || o.Mic != "" || o.Monitor != "" {
		return usesBoundMic(o)
	}
	return micAutoEnabled(o)
}

// Called once per launch or deliberate settings change, never by the polling
// loop. Ordinary playback never starts setup or requests elevation.
func (s *Studio) autoMic() {
	if s.webOnly || startQuad == nil || s.keyPath != "" || s.leaving() || s.quad.Load() != nil || s.gate == nil || s.gate.problem != "" {
		return
	}
	active := s.current.Load()
	if active == nil || !wantsMic(active.lib.Options) {
		return
	}
	if err := s.setQuad("start"); err != nil {
		message := err.Error()
		s.micFailure.Store(&message)
		s.quadMessage.Store(message)
		s.note(err.Error())
	}
}

// USB devices can appear shortly after the audio service or the desktop.
// Do not fall back to another input or launch multiple players while waiting.
func (q *quadRun) waitInput(ctx context.Context, target string, lookup func(string) (audio.Endpoint, string, error), delay time.Duration, retry func() bool) (audio.Endpoint, error) {
	unavailable := errors.New("Подключи установленный микрофон и выбери тот же вход в Dota 2")
	for n := 0; ; n++ {
		if n >= 5 {
			// Keep a single, cancellable session on a slow automatic retry.
			if retry == nil || !retry() {
				return audio.Endpoint{}, unavailable
			}
			delay = 3 * time.Second
		}
		if n > 0 {
			select {
			case <-ctx.Done():
				return audio.Endpoint{}, ctx.Err()
			case <-time.After(delay):
			}
		}
		if q.stopping.Load() || ctx.Err() != nil {
			return audio.Endpoint{}, context.Canceled
		}
		if d, _, err := lookup(target); err == nil && d.Input && strings.EqualFold(d.ID, target) {
			if n >= 5 && !retry() {
				return audio.Endpoint{}, unavailable
			}
			return d, nil
		}
		q.micState.Store(quadMissing)
	}
}

// Only used before the launcher's Steam request. Wait for the normal player to finish checking the installed device.
func (s *Studio) waitForMic() error { return s.awaitMic(6 * time.Second) }

func (s *Studio) awaitMic(limit time.Duration) error {
	timeout := time.NewTimer(limit)
	defer timeout.Stop()
	tick := time.NewTicker(75 * time.Millisecond)
	defer tick.Stop()
	var recovering *quadRun
	for {
		q := s.quad.Load()
		if q == nil {
			if failure := s.micFailure.Load(); failure != nil {
				return errors.New(*failure)
			}
			return nil
		}
		if q.active() {
			return nil
		}
		if q.micState.Load() != 0 {
			recovering = q
		}
		select {
		case <-s.ctx.Done():
			return s.ctx.Err()
		case <-timeout.C:
			if q == s.quad.Load() && q.active() {
				return nil
			}
			// The Steam deadline only bounds the launcher. USB recovery can
			// continue in the background; the helper has its own start timeout.
			if q == recovering || q.micState.Load() != 0 {
				return errors.New("Ждём восстановления микрофона")
			}
			if q == s.quad.Load() && !q.active() {
				q.stopping.Store(true)
			}
			return errors.New("Микрофон не ответил вовремя. Проверь подключение в разделе «Звук»")
		case <-tick.C:
		}
	}
}
