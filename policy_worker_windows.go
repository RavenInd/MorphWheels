package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"example.com/gachiduo/internal/dotakeys"
	"golang.org/x/sys/windows"
)

// A timed-out worker can outlive its parent while unwinding a Windows call.
// Hold the named handle for the entire operation, including rollback.
func lockInputPolicy() (func(), error) {
	h, err := windows.CreateMutex(nil, false, wide(`Local\MorphWheels-Dota-InputPolicy`))
	if err != nil {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return nil, err
	}
	return func() { windows.CloseHandle(h) }, nil
}

type policyRequest struct {
	Account string
	PID     uint32
	Input   string
	Recover bool
}

func init() {
	policyWorker = func() {
		dec := json.NewDecoder(io.LimitReader(os.Stdin, 1024))
		var req policyRequest
		if dec.Decode(&req) != nil {
			return
		}
		// A closed pipe, including termination of the client, runs the rollback.
		cancel := make(chan struct{})
		go func() { var ignored any; _ = dec.Decode(&ignored); close(cancel) }()
		report := req.work(cancel)
		_ = json.NewEncoder(os.Stdout).Encode(report)
	}
}

func (req policyRequest) work(cancel <-chan struct{}) policyReport {
	unlock, err := lockInputPolicy()
	if err != nil {
		return policyReport{Step: "restore_pending"}
	}
	defer unlock()
	failure := policyReport{Step: "game_unavailable"}
	dir, e := os.UserConfigDir()
	if e != nil || !filepath.IsAbs(dir) || req.PID == 0 {
		return failure
	}
	if pid, known := dotaProcess(); !known || pid != req.PID {
		return failure
	}
	h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, req.PID)
	if e != nil {
		return failure
	}
	defer windows.CloseHandle(h)
	var buf [32768]uint16
	size := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) != nil {
		return failure
	}
	cfg, e := dotaConfigDir(dotakeys.SteamRoots())
	if e != nil {
		return failure
	}
	game := filepath.Dir(filepath.Dir(filepath.Dir(cfg)))
	expected := filepath.Join(game, "bin", "win64", "dota2.exe")
	if !strings.EqualFold(windows.UTF16ToString(buf[:size]), expected) {
		return failure
	}
	win := winPolicy{pid: req.PID, process: h}
	cycle := policyCycle{stamp: func() uint32 { return uint32(windows.DurationSinceBoot() / time.Millisecond) }, record: filepath.Join(dir, "GachiDuo", policyFile)}
	cycle.allow = func() bool {
		select {
		case <-cancel:
			return false
		default:
		}
		return win.alive() && restartDefaults(req.Input)
	}
	cycle.hold = func(d time.Duration) {
		select {
		case <-cancel:
		case <-time.After(d):
		}
	}
	if !req.Recover {
		id, name, installed, err := installedMic()
		cycle.report.Saved = "unknown"
		if dir, _, e := dotakeys.LocalConfig(); e == nil {
			v, err := findVoice(dir)
			cycle.report.Saved = savedDotaInput(v, err, id, name)
		}
		if cycle.report.Saved == "different" {
			cycle.report.Step = "different_input"
			return cycle.report
		}
		// A cancelled preflight must not disable future attempts as a
		// permanent mismatch of the Windows default inputs.
		if !cycle.allow() {
			select {
			case <-cancel:
				cycle.report.Step = "cancelled"
			default:
				cycle.report.Step = "defaults_differ"
			}
			return cycle.report
		}
		if err != nil || !installed || !strings.EqualFold(req.Input, id) {
			cycle.report.Step = "defaults_differ"
			return cycle.report
		}
		// Independent check: the process must be capturing from this exact input.
		live := captureSessions(context.Background())
		if len(live) != 1 || !strings.EqualFold(live[0], id) {
			cycle.report.Step = "input_unverified"
			return cycle.report
		}
	}
	code := win.run(func(api appPolicy) {
		cycle.api = api
		if req.Recover {
			cycle.recover()
		} else if req.Account != "" {
			cycle.viaDota(win, req)
		} else {
			cycle.apply(req.Input)
		}
	})
	if code != 0 {
		cycle.report.Step = "unsupported"
		cycle.report.HRESULT = code
		return cycle.report
	}
	return cycle.report
}

// This gate intentionally does not depend on matchAllowed. A verified
// capture pair in a lobby may warm up, but still cannot send a clip.
func (s *Studio) cycleBlock(route policyRoute) string {
	q := route.run
	switch {
	case s.gate.problem != "":
		return "setup"
	case !s.game.Load() || s.gamePID.Load() != route.pid || s.leaving() || s.ctx.Err() != nil:
		return "game"
	case s.paused.Load():
		return "paused"
	case s.playing.Load():
		return "playing"
	case s.configuring.Load() || s.usbBusy():
		return "configuration"
	case q == nil || s.quad.Load() != q || !q.active() || q.recovery.Load() != route.usb || q.input.Load() == nil:
		return "input"
	}
	lib, keys := s.current.Load(), s.bindings.Load()
	if lib == nil || keys == nil || !micAutoEnabled(lib.lib.Options) {
		return "auto_ptt_off"
	}
	k := withDefaults(*keys, lib.lib.Options)
	for _, key := range []string{k.TeamPTT, k.PartyPTT} {
		if vk := baseVK(key); vk != 0 && pressed(vk) {
			return "ptt"
		}
	}
	return ""
}

// The control process is separate from the audio callback, heartbeat and UI.
// Only the independently validated D10 phase can grant a route.
func runPolicyWorker(req policyRequest, idle func() bool, status func() uint32) policyReport {
	failed := policyReport{Step: "worker_failed"}
	exe, e := os.Executable()
	if e != nil {
		return failed
	}
	cmd := exec.Command(exe, policyArg)
	pipe, e := cmd.StdinPipe()
	if e != nil {
		return failed
	}
	defer pipe.Close()
	var out bytes.Buffer
	cmd.Stdout = &out
	if cmd.Start() != nil {
		return failed
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	if (!req.Recover && (!idle() || status() != discordRestartWatch)) || json.NewEncoder(pipe).Encode(req) != nil {
		pipe.Close()
		select {
		case <-done:
			return policyReport{Step: "cancelled"}
		case <-time.After(14 * time.Second):
			return policyReport{Step: "restore_pending"}
		}
	}
	var seen policyReport
	tick := time.NewTicker(70 * time.Millisecond)
	defer tick.Stop()
	var closed bool
	start := time.Now()
	for {
		select {
		case err := <-done:
			var r policyReport
			if err != nil || json.Unmarshal(out.Bytes(), &r) != nil || r.Step == "" {
				return failed
			}
			r.First, r.Second, r.Ready = seen.First, seen.Second, seen.Ready
			return r
		case <-tick.C:
			if !req.Recover {
				phase := status()
				seen.observe(phase)
				if !closed && (!idle() || (phase != discordRestartWatch && phase != discordRestartReturn) || time.Since(start) > 9*time.Second) {
					pipe.Close()
					closed = true
				}
			}
			if time.Since(start) > 14*time.Second {
				// Leave the worker free to complete any outstanding restore call.
				return policyReport{Step: "restore_pending"}
			}
		}
	}
}

func recoverInputPolicy(pid uint32) policyReport {
	return runPolicyWorker(policyRequest{PID: pid, Recover: true}, nil, nil)
}

func (s *Studio) startPolicyWatch() {
	if s.webOnly || s.keyPath != "" || s.gate == nil {
		return
	}
	path := filepath.Join(filepath.Dir(s.file), policyFile)
	p := policySchedule{pending: policyPending(path)}
	if p.pending {
		s.policyBusy.Store(true)
		s.policy.Store(&policyReport{Step: "restore_pending", Recovery: true})
	}
	go s.watchPolicy(path, p)
}

func (s *Studio) watchPolicy(path string, p policySchedule) {
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
		}
		q := s.quad.Load()
		route := policyRoute{pid: s.gamePID.Load(), run: q}
		if q != nil {
			route.usb = q.recovery.Load()
		}
		phase := s.discordStatus()
		idle := func() bool { return s.cycleBlock(route) == "" }
		block := ""
		if (phase == discordRestartWatch || phase == discordAmbiguous) && !p.pending {
			block = s.cycleBlock(route)
		}
		front := func() bool {
			if block == "" {
				block = gameBlock(route.pid)
			}
			return block == ""
		}
		started := time.Now()
		if !p.schedule(started, route, phase, block == "", func() string { return bridgeRequested(filepath.Dir(path)) }, front) {
			s.publishWait(p.waiting(started, phase, block))
			continue
		}
		s.publishWait(policyWait{})
		s.policyBusy.Store(true)
		bootStart := uint32(windows.DurationSinceBoot() / time.Millisecond)
		var armMS int64
		// A previous client may have left a record since startup.
		recoverOnly := p.pending || policyPending(path)
		running := policyReport{Step: "running", Attempt: p.attempts, Recovery: recoverOnly, Recheck: p.recheck && !recoverOnly}
		account := p.bridgeAccount
		p.bridgeAccount = ""
		if account != "" && !recoverOnly {
			running.Method = "dota"
		}
		s.policy.Store(&running)
		var r policyReport
		var ticket uint32
		if recoverOnly {
			r = recoverInputPolicy(route.pid)
		} else if idle() {
			input := q.input.Load()
			switch {
			case input == nil:
				r.Step = "input_unverified"
			case account != "" && !s.bridgeKeysFree():
				r.Step = "dota_conflict"
			default:
				req := policyRequest{PID: route.pid, Input: input.ID, Account: account}
				stillIdle := func() bool { return idle() && q.input.Load() == input && (account == "" || s.bridgeKeysFree()) }
				armStart := time.Now()
				ticket = q.armObserver(s.ctx, stillIdle)
				armMS = time.Since(armStart).Milliseconds()
				if ticket == 0 {
					r.Step = "observer_unavailable"
				} else {
					r = runPolicyWorker(req, stillIdle, s.discordStatus)
				}
			}
		} else {
			r.Step = "cancelled"
		}
		r.Attempt, r.Recovery, r.Recheck = running.Attempt, recoverOnly, running.Recheck
		if running.Method == "dota" {
			r.Method = "dota"
			if r.Step == "worker_failed" || r.Step == "restore_pending" && !policyPending(path) {
				r.Step = "dota_check_input"
			}
		}
		if r.verifyRoute() {
			// Check readiness again after rollback. The worker may have
			// observed a ready route that disappeared before it returned.
			r.Ready = false
			deadline := time.Now().Add(6200 * time.Millisecond)
			for s.ctx.Err() == nil && time.Now().Before(deadline) && s.gamePID.Load() == route.pid &&
				s.quad.Load() == q && q.recovery.Load() == route.usb {
				r.observe(s.discordStatus())
				if r.Ready {
					break
				}
				time.Sleep(70 * time.Millisecond)
			}
			r.finish()
		}
		if ticket != 0 {
			q.finishObserver(ticket, &r)
		}
		if policyPending(path) || (recoverOnly && !r.recoveryComplete()) {
			r.Step = "restore_pending"
		}
		if q != nil && s.quad.Load() == q && s.discordStatus() == discordRestartReturn && !r.Ready && (r.Writes > 0 || r.Taps > 0 || recoverOnly) {
			// Do not combine one automatic edge with a later manual attempt.
			q.resetWatch.Store(true)
		}
		now := time.Now()
		r.ElapsedMS = now.Sub(started).Milliseconds()
		r.recordSteps(bootStart, armMS)
		p.done(now, r)
		s.policyBusy.Store(p.pending)
		s.policy.Store(&r)
	}
}
