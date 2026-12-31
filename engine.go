package main

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/render"
	"example.com/gachiduo/internal/wheel"
)

// Only the platform event loop mutates this state.
type live struct {
	voiceHold    voiceNotice
	wheelMic     *quadRun
	listen       func(context.Context, audio.Route, []byte) error // injectable for isolated tests
	monitor      *atomic.Pointer[string]
	directTarget string
	st           *Studio
	active       *session
	selected     int
	lastSlot     map[int]int
	cache        map[int]*render.Dial
	idleFrom     time.Time
	lastCommit   [2]time.Time
	deadline     time.Time
	pttDown      time.Time
	clip         clipReport
	progress     *atomic.Uint32
	play         func(context.Context, audio.Route, []byte) error
	release      func() error
	trigger      string
	quickMode    bool
	quickAt      time.Time
	ptt          func(string) (func() error, error)
	deliver      func(wheel.Key, string, string) error
}

func (a *app) syncLibrary() bool {
	if a.st == nil {
		return false
	}
	s := a.st.current.Load()
	if a.st.stopping.Swap(false) {
		reason := "stop"
		switch {
		case a.st.leaving():
			reason = "client_exit"
		case a.st.paused.Load():
			reason = "paused"
		case a.active != s:
			reason = "settings_changed"
		case a.clip.Route == "microphone" && !a.st.micAvailable():
			reason = "mic_disconnected"
		}
		a.abortFor(reason)
	} else if a.g.Active != 0 || a.trigger != "" || a.cancel != nil {
		if a.st.paused.Load() {
			a.abortFor("paused")
		} else if !a.st.matchAllowed() {
			a.abortFor("match_unconfirmed")
		}
	}
	// Include both the pre-roll and the PTT tail in disconnect handling.
	if a.release != nil && a.clip.Route == "microphone" {
		if !a.st.micAvailable() {
			a.stopFor("mic_disconnected")
		}
	}
	if a.release != nil && a.st.cableWarning.Load() {
		a.stopFor("output_warning")
		a.st.note("Выбери наушники для звука Windows")
	}
	if a.cancel != nil && !a.deadline.IsZero() && time.Now().After(a.deadline) {
		a.abortFor("timeout")
		a.st.note("Достигнут предел воспроизведения")
	}
	if a.quickMode && time.Since(a.quickAt) >= wheel.Timeout {
		a.abortFor("wheel_timeout")
	}
	bindings := a.st.effective(s.lib.Options)
	if a.active == s && a.bindings.TeamPTT == bindings.TeamPTT && a.bindings.PartyPTT == bindings.PartyPTT && a.bindings.TeamChat == bindings.TeamChat && a.bindings.AllChat == bindings.AllChat {
		return false
	}
	a.abortFor("settings_changed")
	a.g = wheel.Gesture{}
	a.active = s
	a.lastSlot = make(map[int]int)
	a.cache = make(map[int]*render.Dial)
	a.bindings = bindings
	a.dial = make(map[wheel.Key]*render.Dial)
	a.dirty = true
	return true
}
func (a *app) begin(hot string, p wheel.Point) bool {
	m, ok := a.active.shortcuts[hot]
	if !ok || !a.st.matchAllowed() || a.st.paused.Load() || a.st.leaving() {
		return false
	}
	if a.trigger != "" {
		a.abortFor("second_shortcut")
		return false
	}
	a.st.stopTest()
	r := a.active.wheels()[m.index]
	k := r.channel()
	a.selected = m.index
	a.trigger = hot
	a.quickMode = m.random
	if k == wheel.Sound {
		a.wheelMic = a.st.quad.Load()
		if reason := a.voiceBlocked(); reason != voiceAvailable {
			a.showVoiceNotice(reason)
			return true
		}
	}
	if m.random {
		a.quickAt = time.Now()
		return true
	}
	d := a.cache[m.index]
	if d == nil {
		if len(a.cache) >= maxWheels {
			clear(a.cache)
			clear(a.dial)
		}
		labels := r.labels()
		for i, it := range r.Items {
			if r.Kind != "sound" {
				labels[i] = it.Text
			}
		}
		d = render.NewSized(k, labels, a.diameter())
		a.cache[m.index] = d
	}
	name := r.Kind
	if name == "sound" {
		name = "voice"
	}
	d.Hint = a.bindings.Hint(name)
	o := a.active.lib.Options
	if k == wheel.Sound {
		if q := a.st.quad.Load(); q != nil {
			d.Hint = q.micHint()
			if d.Hint == "" {
				d.Hint = "Микрофон · PTT " + a.bindings.TeamPTT
			}
		} else if !o.AutoPTT {
			d.Hint = "PTT вручную"
		} else if a.bindings.TeamPTT == "" {
			d.Hint = "Назначь PTT команды"
		} else if o.LocalPTT {
			d.Hint = "PTT · локальный звук"
		} else {
			d.Hint = "Авто-PTT · " + a.bindings.TeamPTT
		}
	} else if o.TextMode == "local" {
		d.Hint = "Без отправки"
	} else if o.TextMode == "copy" {
		d.Hint = "Только копирование"
	}
	d.English = o.Language == "en"
	if d.English {
		d.Hint = englishStatus(d.Hint)
	}
	a.dial[k] = d
	a.down(k, p)
	return true
}
func (a *app) finish(hot string, p wheel.Point, ok bool) {
	if hot == "" || hot != a.trigger {
		return
	}
	// Never turn a press that began on the loading card into a selection.
	if a.voiceHold != voiceAvailable {
		a.dismissNotice()
		return
	}
	if a.active.wheels()[a.selected].channel() == wheel.Sound {
		if a.voiceBlocked() != voiceAvailable {
			a.dismissNotice()
			return
		}
		a.wheelMic = nil
	}
	a.trigger = ""
	valid := ok && a.st.matchAllowed() && !a.st.leaving() && !a.st.paused.Load() && a.st.current.Load() == a.active
	r := a.active.wheels()[a.selected]
	if a.quickMode {
		a.quickMode = false
		if valid && time.Since(a.quickAt) < wheel.Timeout {
			a.perform(r.channel(), randomSlot(len(r.Items), a.lastSlot[a.selected]))
		}
		return
	}
	a.up(r.channel(), p, valid)
}
func (a *app) inputAllowed() bool {
	return a.st != nil && !a.st.usbBusy() && a.st.current.Load() == a.active && !a.st.paused.Load() && !a.st.stopping.Load() && !a.st.leaving() && a.st.matchAllowed() && (a.st.ctx == nil || a.st.ctx.Err() == nil)
}
func (a *app) perform(k wheel.Key, n int) {
	if !a.inputAllowed() {
		return
	}
	o := a.active.lib.Options
	report := func(v string) { a.st.note(v); a.st.outcome(k, v) }
	channel := 0
	if k == wheel.Sound {
		channel = 1
	}
	if time.Since(a.lastCommit[channel]) < time.Duration(o.Interval)*time.Millisecond {
		report("Пропуск · ещё не прошёл интервал между действиями")
		return
	}
	r := a.active.wheels()[a.selected]
	if n < 1 || n > len(r.Items) || r.channel() != k {
		return
	}
	// A selection during recovery must not consume the cooldown, queue
	// a clip for later, open PTT or fall through to a legacy audio route.
	q := a.st.quad.Load()
	if k == wheel.Sound && a.st.policyBusy.Load() {
		if q != nil {
			q.discordSkips.Add(1)
		}
		report("Ошибка звука · " + quadProblem(13).Error())
		return
	}
	if k == wheel.Sound && q != nil {
		if hint := q.micHint(); hint != "" {
			report(hint + ". Повтори фразу после подключения")
			return
		}
		phase, stats := q.discordPhase.Load(), q.captureStats.Load()
		if err := checkCaptureRoute(phase, stats); err != nil {
			q.discordSkips.Add(1)
			msg := "Ошибка звука · " + err.Error()
			if failure, ok := err.(*routeFailure); ok && failure.code == "MW12" {
				r := a.requestRouteCheck(q, phase)
				msg += blockedRouteStatus(phase, stats, r)
			}
			report(msg)
			return
		}
		if !o.AutoPTT {
			report("Авто-PTT выключен. Фраза не отправлена")
			return
		}
		if !q.active() {
			report("Дождись подключения микрофона в разделе «Звук»")
			return
		}
		if a.release != nil {
			report("Дождись окончания фразы")
			return
		}
		if err := q.canSubmit(); err != nil {
			report("Ошибка звука · " + err.Error())
			return
		}
	}
	it := r.Items[n-1]
	a.lastCommit[channel] = time.Now()
	a.lastSlot[a.selected] = n
	if k != wheel.Sound {
		if o.TextMode == "local" {
			a.st.outcome(k, "Отправка выключена · фраза осталась в панели")
			a.st.message.Store(r.Name + " · " + it.Text)
			return
		}
		if a.release != nil {
			report("Сначала заверши голосовую фразу")
			return
		}
		if a.deliver == nil {
			report("Нет доступа к буферу обмена")
			return
		}
		bind := a.bindings.TeamChat
		if k == wheel.All {
			bind = a.bindings.AllChat
		}
		if o.TextMode == "send" {
			if !safeChat(it.Text) {
				report("Отменено · в чат можно отправлять только одну строку без команд")
				return
			}
			if err := checkChat(a.active, bind, a.bindings.TeamChat == a.bindings.AllChat); err != nil {
				report(err.Error())
				return
			}
		}
		if err := a.deliver(k, it.Text, bind); err != nil {
			report("Чат · " + err.Error())
			return
		}
		if o.TextMode == "copy" {
			report("Скопировано · " + r.Name)
		} else {
			if a.st.english() {
				report("Input sent · " + bind + " · delivery unconfirmed")
			} else {
				report("Отправлен ввод · " + bind + " · доставка в Dota не подтверждена")
			}
		}
		return
	}
	if q == nil && startQuad != nil && !a.st.webOnly && wantsMic(o) {
		// Never open a live mic with a bare PTT when auto-connection failed.
		if o.MuteHeadphones {
			report("Микрофон не подключён. Проверь раздел «Звук»")
			return
		}
		// Ignore legacy endpoints on this copy even when the installed mic
		// could not be opened. A local copy may use only the headphone sink.
		o.Output, o.Mic, o.Monitor = "", "", ""
		o.AutoPTT, o.LocalPTT = false, false
	}
	if q != nil {
		// This mode applies to committed sound slots only, never to editor previews.
		// Keep the saved route intact for the next launch.
		o.Direct, o.Virtual, o.LocalPTT = true, false, false
		o.Output, o.Mic, o.Monitor = "", "", ""
		o.Before = max(150, o.Before)
		o.After = max(150, o.After)
	}
	a.stopFor("new_clip")
	route := audio.Route{Output: o.Output, Mic: o.Mic}
	if o.Virtual {
		route.Output = a.st.virtual
		if route.Output == "" {
			report("Перезапусти приложение для создания входа PipeWire")
			return
		}
	}
	if it.Gain*o.Volume/100 == 0 {
		report("Клип заглушён. Проверь громкость колеса и фразы")
		return
	}
	play := a.play
	localOnly := q == nil && startQuad != nil && !a.st.webOnly && !o.Virtual && !o.Direct && o.Output == ""
	if localOnly {
		if o.MuteHeadphones {
			report("Прослушивание отключено. Подключи микрофон в разделе «Звук»")
			return
		}
		// Select the local output after PTT validation. It is not a voice route.
	}
	if q != nil {
		play = q.play
	} else if o.Direct {
		var err error
		play, err = prepareDirect(o, a.directTarget)
		if err != nil {
			report(err.Error())
			return
		}
	}
	if o.AutoPTT {
		if a.st.cableWarning.Load() {
			report("Авто-PTT приостановлен. Выбери наушники для звука Windows")
			return
		}
		if a.bindings.TeamPTT == "" {
			report("Назначь командный PTT в «Клавиши Dota 2»")
			return
		}
		if a.ptt == nil || (!o.Direct && route.Output == "" && !o.LocalPTT) || !a.inputAllowed() || !validVoiceKey(a.active, a.bindings.TeamPTT, a.bindings.PartyPTT, a.bindings.TeamChat, a.bindings.AllChat) {
			report("Проверь кнопку командного PTT и маршрут клипа")
			return
		}
		release, e := a.ptt(a.bindings.TeamPTT)
		if e != nil {
			report("PTT · " + e.Error())
			return
		}
		a.pttDown = time.Now()
		a.release = release
		a.st.outcome(k, "Запрошено нажатие PTT · "+a.bindings.TeamPTT)
	} else {
		a.st.outcome(k, "PTT вручную")
	}
	a.serial++
	id := a.serial
	limit := 15 * time.Second
	if q != nil {
		limit = 18 * time.Second
	} // 10 s PCM + warm-up, stream discovery, tail and drain
	ctx, cancel := context.WithTimeout(a.st.ctx, limit)
	a.cancel = cancel
	a.deadline = time.Now().Add(limit)
	a.st.playing.Store(true)
	a.st.note("Звук · " + it.Label)
	if play == nil {
		play = audio.Play
	}
	raw := gain(it.Sound[44:], it.Gain*o.Volume/100)
	if localOnly {
		route.Output = o.Headphones
	}
	if q != nil && !o.MuteHeadphones {
		// Use the same immutable post-gain PCM and no mic. The cue is sent after
		// the game opens the stream, not at key-down. Never gate PTT on headphones.
		status := new(atomic.Pointer[string])
		a.monitor = status
		sink := a.listen
		if sink == nil {
			sink = audio.Play
		}
		play = func(ctx context.Context, _ audio.Route, b []byte) error {
			return q.send(ctx, b, func() {
				a.wg.Add(1)
				go func() {
					defer a.wg.Done()
					value := "ok"
					if err := sink(ctx, audio.Route{Output: o.Headphones}, b); err != nil {
						value = "unavailable"
						if ctx.Err() != nil {
							value = "interrupted"
						}
					}
					status.Store(&value)
				}()
			})
		}
	}
	duration := time.Duration(len(raw)) * time.Second / (audio.Rate * 2)
	a.clip = clipReport{ClipMs: duration.Milliseconds(), Route: "local", Result: "playing"}
	if q != nil {
		a.clip.Route = "microphone"
		if o.MuteHeadphones {
			a.clip.Monitor = "off"
		} else {
			a.clip.Monitor = "pending"
		}
	} else if o.Direct {
		a.clip.Route = "direct"
	} else if route.Output != "" && !localOnly {
		a.clip.Route = "output"
	}
	// Keep progress local to the clip. An old worker cannot change a
	// newer clip after the event loop cancels its context and releases PTT.
	progress := new(atomic.Uint32)
	a.progress = progress
	snapshot := a.clip
	a.st.lastClip.Store(&snapshot)
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer cancel()
		a.audioMu.Lock()
		defer a.audioMu.Unlock()
		var err error
		if o.AutoPTT {
			err = waitDelay(ctx, o.Before)
		}
		if err == nil && ctx.Err() == nil {
			var done chan error
			if o.Monitor != "" {
				done = make(chan error, 1)
				a.wg.Add(1)
				go func() { defer a.wg.Done(); done <- audio.Play(ctx, audio.Route{Output: o.Monitor}, raw) }()
			}
			started := time.Now()
			progress.Store(1)
			err = play(ctx, route, raw)
			if err == nil && o.AutoPTT {
				// A backend may only have queued the PCM. Never release before the
				// final sample, or before an actual drain that took longer.
				progress.Store(2)
				remaining := duration - time.Since(started)
				err = waitFor(ctx, max(remaining, 0)+time.Duration(o.After)*time.Millisecond)
			}
			if done != nil {
				if err != nil {
					// A failed clip must release PTT immediately, even if monitoring is still running.
					// The deferred cancel stops the monitor after the main loop is notified.
					select {
					case a.done <- result{id, err}:
					case <-ctx.Done():
					}
					return
				}
				select {
				case me := <-done:
					if err == nil && me != nil {
						err = fmt.Errorf("мониторинг · %v", me)
					}
				case <-ctx.Done():
				}
			}
		}
		select {
		case a.done <- result{id, err}:
		case <-ctx.Done():
		}
	}()
}
func waitDelay(ctx context.Context, ms int) error {
	return waitFor(ctx, time.Duration(ms)*time.Millisecond)
}
func waitFor(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return ctx.Err()
	}
}

// Only the platform event loop owns these timings. Persist no user strings,
// file paths, device identifiers, or shortcut names in exported diagnostics.
type clipReport struct {
	CancelReason  string `json:"cancelReason,omitempty"`
	Stage         string `json:"stage,omitempty"`
	ReleaseFailed bool   `json:"pttReleaseFailed,omitempty"`
	Monitor       string `json:"monitor,omitempty"`
	Code          string `json:"code,omitempty"`
	Route         string `json:"route"`
	Result        string `json:"result"`
	ClipMs        int64  `json:"clipMs"`
	HeldMs        int64  `json:"pttHeldMs"`
}

func (a *app) releaseVoice(state string, err error) {
	if a.st != nil {
		a.st.playing.Store(false)
	}
	held := "PTT вручную"
	if a.release != nil {
		heldMs := time.Since(a.pttDown).Milliseconds()
		if e := a.release(); e != nil {
			a.clip.ReleaseFailed = true
		}
		a.release = nil
		a.clip.HeldMs = heldMs
		held = fmt.Sprintf("PTT %s · %d мс", a.bindings.TeamPTT, heldMs)
	}
	if a.st == nil || a.clip.Route == "" {
		return
	}
	report := a.clip
	if a.progress != nil {
		if state == "cancelled" || err != nil {
			report.Stage = []string{"lead", "transfer", "tail"}[a.progress.Load()]
		}
		a.progress = nil
	}
	if a.monitor != nil {
		if result := a.monitor.Load(); result != nil {
			report.Monitor = *result
		}
		a.monitor = nil
	}
	a.clip = clipReport{}
	report.Result = state
	stage := "Остановлено"
	if err != nil {
		report.Result = "error"
		if why, ok := err.(*routeFailure); ok {
			report.Code = why.code
		}
		stage = "Ошибка звука · " + err.Error()
	} else if state == "complete" {
		stage = "Воспроизведение завершено"
	}
	dest := "Только у тебя · клип не направлялся в Dota"
	switch report.Route {
	case "microphone":
		dest = "Микрофон · передача прервана"
		if state == "complete" && err == nil {
			dest = "Микрофон · эффект обработал фразу. Приём командой не подтверждён"
		}
	case "direct":
		dest = "Прямой режим · приём командой не подтверждён"
	case "output":
		dest = "Выбранный выход · приём командой не подтверждён"
	}
	if report.Monitor == "ok" {
		dest += " · Копия воспроизведена в наушниках"
	} else if report.Monitor == "unavailable" {
		dest += " · Проверь выход наушников"
	}
	if report.ReleaseFailed {
		if a.st.english() {
			held += " · PTT release not confirmed. Release the key manually"
		} else {
			held += " · Отпускание PTT не подтверждено. Отпусти кнопку вручную"
		}
	}
	if report.CancelReason != "" {
		stage = englishOrLocalStop(a.st.english(), report.CancelReason)
	}
	a.st.lastClip.Store(&report)
	if a.st.english() {
		if held == "PTT вручную" {
			held = "Manual PTT"
		} else {
			held = strings.ReplaceAll(held, " мс", " ms")
		}
		dest = "Local playback only"
		if report.Route == "microphone" {
			dest = "Microphone · reception unconfirmed"
		} else if report.Route == "direct" {
			dest = "Direct · reception unconfirmed"
		} else if report.Route == "output" {
			dest = "Selected output · reception unconfirmed"
		}
		if report.Monitor == "ok" {
			dest += " · Headphones playback complete"
		} else if report.Monitor == "unavailable" {
			dest += " · Check headphones output"
		}
		a.st.outcome(wheel.Sound, fmt.Sprintf("%s · clip %d ms · %s · %s", englishStatus(stage), report.ClipMs, held, dest))
	} else {
		a.st.outcome(wheel.Sound, fmt.Sprintf("%s · клип %d мс · %s · %s", stage, report.ClipMs, held, dest))
	}
	if report.Route == "local" && err == nil && state == "complete" {
		a.st.note("Клип воспроизведён только у тебя · проверь «Звук»")
	} else {
		a.st.note(stage)
	}
}
