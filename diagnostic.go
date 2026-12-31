package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"sync"
	"time"
)

type usage struct {
	Seconds, CPUms, ResidentKiB, PrivateKiB, Handles, GDI, HeapKiB, Goroutines int64
}

// Only measure CPU-side drawing, excluding the compositor and the game.
type frameStats struct {
	sync.Mutex
	count, totalUS, peakUS, slow int64
}

func (s *frameStats) add(d time.Duration) {
	us := d.Microseconds()
	s.Lock()
	s.count++
	s.totalUS += us
	s.peakUS = max(s.peakUS, us)
	if us > 16667 {
		s.slow++
	}
	s.Unlock()
}
func (s *frameStats) snapshot() map[string]int64 {
	s.Lock()
	defer s.Unlock()
	return map[string]int64{"count": s.count, "meanUs": s.totalUS / max(s.count, 1), "maxUs": s.peakUS, "over16ms": s.slow}
}

type logbook struct {
	sync.Mutex
	start   time.Time
	samples []usage
}

func (l *logbook) add(u usage) {
	l.Lock()
	defer l.Unlock()
	if len(l.samples) >= 121 {
		copy(l.samples, l.samples[1:])
		l.samples = l.samples[:120]
	}
	l.samples = append(l.samples, u)
}
func (l *logbook) sample() usage {
	u := processUsage()
	u.Seconds = int64(time.Since(l.start) / time.Second)
	u.Goroutines = int64(runtime.NumGoroutine())
	m := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(m)
	u.HeapKiB = int64(m[0].Value.Uint64() / 1024)
	return u
}
func (l *logbook) run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		l.add(l.sample())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
func (s *Studio) diagnostic() map[string]any {
	a := s.current.Load()
	l := &s.logbook
	l.Lock()
	series := append([]usage{}, l.samples...)
	l.Unlock()
	if !l.start.IsZero() {
		series = append(series, l.sample())
	}
	// Explicit whitelist. Do not export free-form status, device IDs, keys, user data or paths.
	gsi := "unavailable"
	if g := s.gate; g != nil && g.problem == "" {
		gsi = "waiting"
		if v := g.latest.Load(); v != nil && time.Since(v.at) < gsiTTL {
			gsi = "outside"
			if s.matchAllowed() {
				gsi = "map"
			}
		}
	}
	return map[string]any{"version": version, "build": 35, "os": runtime.GOOS, "arch": runtime.GOARCH, "overlay": s.ready.Load(), "game": s.game.Load(), "gsi": gsi, "paused": s.paused.Load(), "playing": s.playing.Load(), "cableWarning": s.cableWarning.Load(), "quadSession": s.quadStatus(), "discordRoute": s.routeCounters(), "lastAutoReconnect": s.policy.Load(), "cycleWait": s.policyWait.Load(), "matchSharedMs": s.matchSharedMS(), "matchStages": s.matchStages(), "liveSharedRouteReady": s.sharedRouteReady(), "audioPackagePinned": audioPackagePin != "", "direct": a.lib.Options.Direct, "packs": len(a.lib.Packs), "wheels": len(a.wheels()), "lastClip": s.lastClip.Load(), "setupProcessToPageMs": installerReadyMS(), "engineSamples": series, "overlayDraw": s.drawStats.snapshot(), "overlayPlacement": s.lastPlacement.Load()}
}
func localExport(dir, pattern string, data any) (string, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	f, e := os.CreateTemp(dir, pattern)
	if e != nil {
		return "", e
	}
	if p, ok := data.(Profile); ok {
		e = writePack(f, p)
	} else {
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		e = enc.Encode(data)
	}
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		os.Remove(f.Name())
		return "", e
	}
	return f.Name(), nil
}
func (s *Studio) export(report bool, rev int) (string, error) {
	home, e := os.UserHomeDir()
	if e != nil {
		return "", e
	}
	folder := filepath.Join(home, "MorphWheels")
	if report {
		report := s.diagnostic()
		report["offlineDiagnosticDLL"] = offlineVoice()
		report["systemEffect"] = "not tested by offline diagnostic"
		return localExport(folder, "diagnostics-*.json", report)
	}
	a := s.current.Load()
	if a.lib.Revision != rev {
		return "", errors.New("Пак уже изменился. Обнови окно")
	}
	return localExport(folder, "pack-*.gdpack", a.lib.Packs[a.lib.Active])
}
