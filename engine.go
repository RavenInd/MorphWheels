package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/render"
	"example.com/gachiduo/internal/wheel"
)

// Only the platform event loop mutates this state.
type live struct {
	directTarget string
	st           *Studio
	active       *session
	selected     int
	lastSlot     map[int]int
	cache        map[int]*render.Dial
	lastCommit   [2]time.Time
	deadline     time.Time
	pttDown      time.Time
	clip         clipReport
	play         func(context.Context, audio.Route, []byte) error
	release      func()
	trigger      string
	quickMode    bool
	quickAt      time.Time
	ptt          func(string) (func(), error)
	deliver      func(wheel.Key, string, string) error
}

func (a *app) syncLibrary() bool {
	if a.st == nil {
		return false
	}
	s := a.st.current.Load()
	if a.st.stopping.Swap(false) || (a.st.paused.Load() || !a.st.matchAllowed()) && (a.g.Active != 0 || a.trigger != "" || a.cancel != nil) {
		a.abort()
	}
	if a.release != nil && a.st.cableWarning.Load() {
		a.stop()
		a.st.note("Выбери наушники для звука Windows")
	}
	if a.cancel != nil && !a.deadline.IsZero() && time.Now().After(a.deadline) {
		a.abort()
		a.st.note("Достигнут предел воспроизведения")
	}
	if a.quickMode && time.Since(a.quickAt) >= wheel.Timeout {
		a.abort()
	}
	bindings := a.st.effective(s.lib.Options)
	if a.active == s && a.bindings.TeamPTT == bindings.TeamPTT && a.bindings.PartyPTT == bindings.PartyPTT && a.bindings.TeamChat == bindings.TeamChat && a.bindings.AllChat == bindings.AllChat {
		return false
	}
	a.abort()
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
		a.abort()
		return false
	}
	a.st.stopTest()
	r := a.active.wheels()[m.index]
	k := r.channel()
	a.selected = m.index
	a.trigger = hot
	a.quickMode = m.random
	if m.random {
		a.quickAt = time.Now()
		return true
	}
	d := a.cache[m.index]
	if d == nil {
		if len(a.cache) >= 4 {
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
		if !o.AutoPTT {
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
	return a.st != nil && a.st.current.Load() == a.active && !a.st.paused.Load() && !a.st.stopping.Load() && !a.st.leaving() && a.st.matchAllowed() && (a.st.ctx == nil || a.st.ctx.Err() == nil)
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
	a.stop()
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
	if o.Direct {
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
		if a.ptt == nil || (!o.Direct && route.Output == "" && !o.LocalPTT) || !a.inputAllowed() || strings.Contains(a.bindings.TeamPTT, "+") || !validHot(a.bindings.TeamPTT) || a.bindings.TeamPTT == a.bindings.PartyPTT || a.bindings.TeamPTT == a.bindings.TeamChat || a.bindings.TeamPTT == a.bindings.AllChat {
			report("Проверь кнопку командного PTT и маршрут клипа")
			return
		}
		if occupied(a.active, a.bindings.TeamPTT) {
			report("Клавиша PTT занята")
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
	ctx, cancel := context.WithTimeout(a.st.ctx, 15*time.Second)
	a.cancel = cancel
	a.deadline = time.Now().Add(15 * time.Second)
	a.st.playing.Store(true)
	a.st.note("Звук · " + it.Label)
	if play == nil {
		play = audio.Play
	}
	raw := gain(it.Sound[44:], it.Gain*o.Volume/100)
	duration := time.Duration(len(raw)) * time.Second / (audio.Rate * 2)
	a.clip = clipReport{ClipMs: duration.Milliseconds(), Route: "local", Result: "playing"}
	if o.Direct {
		a.clip.Route = "direct"
	} else if route.Output != "" {
		a.clip.Route = "output"
	}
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
			err = play(ctx, route, raw)
			if err == nil && o.AutoPTT {
				// A backend may only have queued the PCM. Never release before the
				// final sample, or before an actual drain that took longer.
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
	Route  string `json:"route"`
	Result string `json:"result"`
	ClipMs int64  `json:"clipMs"`
	HeldMs int64  `json:"pttHeldMs"`
}

func (a *app) releaseVoice(state string, err error) {
	if a.st != nil {
		a.st.playing.Store(false)
	}
	held := "PTT вручную"
	if a.release != nil {
		heldMs := time.Since(a.pttDown).Milliseconds()
		a.release()
		a.release = nil
		a.clip.HeldMs = heldMs
		held = fmt.Sprintf("PTT %s · %d мс", a.bindings.TeamPTT, heldMs)
	}
	if a.st == nil || a.clip.Route == "" {
		return
	}
	report := a.clip
	a.clip = clipReport{}
	report.Result = state
	stage := "Остановлено"
	if err != nil {
		report.Result = "error"
		stage = "Ошибка звука · " + err.Error()
	} else if state == "complete" {
		stage = "Воспроизведение завершено"
	}
	dest := "Только у тебя · клип не направлялся в Dota"
	switch report.Route {
	case "direct":
		dest = "Прямой режим · приём командой не подтверждён"
	case "output":
		dest = "Выбранный выход · приём командой не подтверждён"
	}
	a.st.lastClip.Store(&report)
	if a.st.english() {
		if held == "PTT вручную" {
			held = "Manual PTT"
		} else {
			held = strings.ReplaceAll(held, " мс", " ms")
		}
		dest = "Local playback only"
		if report.Route == "direct" {
			dest = "Direct · reception unconfirmed"
		} else if report.Route == "output" {
			dest = "Selected output · reception unconfirmed"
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
