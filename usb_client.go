package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

type usbStatus struct {
	Run                int64
	Step, Report, File string
	Done, Passed       bool
}
type usbJob struct {
	state  atomic.Pointer[usbStatus]
	cancel context.CancelCauseFunc
}

var errUSBStop = errors.New("Проверка отменена")
var errUSBGame = errors.New("Закрой Dota 2 и останови воспроизведение")
var errUSBSession = errors.New("Прерван сеанс выбранного микрофона")

func (s *Studio) usbBusy() bool {
	j := s.usb.Load()
	return j != nil && !j.state.Load().Done
}

func (s *Studio) usbAction(action string, run int64) (*usbStatus, error) {
	if action == "status" || action == "cancel" {
		j := s.usb.Load()
		if j == nil {
			return &usbStatus{Done: true}, nil
		}
		v := j.state.Load()
		if action == "cancel" && run == v.Run && !v.Done {
			j.cancel(errUSBStop)
		}
		return v, nil
	}
	if action != "start" || s.webOnly || s.keyPath != "" || usbOpen == nil || usbAbsent == nil || s.leaving() {
		return nil, errors.New("Нужна настольная версия MorphWheels для Windows")
	}
	if !s.configuring.CompareAndSwap(false, true) {
		return nil, errors.New("Уже открыт запрос на изменение микрофона")
	}
	if s.game.Load() || s.playing.Load() || !dotaClosed() {
		s.configuring.Store(false)
		return nil, errUSBGame
	}
	q := s.quad.Load()
	if q == nil || !q.active() || q.input.Load() == nil || !q.input.Load().Input || !micEndpoint.MatchString(q.input.Load().ID) {
		s.configuring.Store(false)
		return nil, errors.New("Дождись подключения микрофона в разделе «Звук»")
	}
	s.stopTest()
	ctx, cancel := context.WithCancelCause(s.ctx)
	j := &usbJob{cancel: cancel}
	first := &usbStatus{Run: time.Now().UnixMilli(), Step: "before"}
	j.state.Store(first)
	s.usb.Store(j)
	s.testWG.Add(1)
	go func() {
		defer s.testWG.Done()
		defer s.configuring.Store(false)
		defer cancel(nil)
		// Stop even during a blocked read. The helper also checks its own
		// foreground window and the unique capture owner throughout each clip.
		watched := make(chan struct{})
		go func() {
			defer close(watched)
			tick := time.NewTicker(250 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					if s.game.Load() || !dotaClosed() {
						cancel(errUSBGame)
						return
					}
					if s.quad.Load() != q || q.stopping.Load() || s.leaving() {
						cancel(errUSBSession)
						return
					}
				}
			}
		}()
		t := usbTrial{q: q, id: q.input.Load().ID, job: j, started: time.Now(), run: first.Run}
		err := t.runChecks(ctx)
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		cancel(nil)
		<-watched
		t.finish(err)
	}()
	return first, nil
}

type usbTrial struct {
	q       *quadRun
	id      string
	job     *usbJob
	run     int64
	started time.Time
	log     strings.Builder
}

func (t *usbTrial) line(format string, values ...any) {
	fmt.Fprintf(&t.log, "+%d мс · %s\r\n", time.Since(t.started).Milliseconds(), fmt.Sprintf(format, values...))
}
func (t *usbTrial) step(name string) {
	t.job.state.Store(&usbStatus{Run: t.run, Step: name, Report: t.log.String()})
}
func (t *usbTrial) runChecks(ctx context.Context) error {
	fmt.Fprintf(&t.log, "MorphWheels %s · A3.4 · основной клиент Windows x64\r\nЛокальная проверка WASAPI · анализ 48000 Гц mono · без Dota, PTT и вывода в наушники\r\n", version)
	steps := [...]string{"before", "after", "repeat"}
	var previous []byte
	var window *micWindow
	for i, step := range steps {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		packet, err := usbPhrase(i)
		if err != nil {
			return errors.New("Не удалось прочитать встроенную фразу")
		}
		t.step(step)
		if !t.q.active() || t.q.input.Load().ID != t.id || !dotaClosed() {
			return errUSBSession
		}
		t.line("Фраза %d · %s · %d мс с метками", i+1, usbClips[i], len(packet)/96)
		p, err := measureUSB(ctx, t.q, t.id, packet, previous, usbOpen)
		r, m := p.Receipt, p.Match
		if p.Frames > 0 {
			t.line("WASAPI · %s · первые 10 мс за %d мс · кадров %d · всего %d мс", p.Format, p.FirstMS, p.Frames, p.TimeMS)
		}
		if p.Frames >= 11520 {
			t.line("До передачи · ненулевых кадров %d/11520 · тишина допустима", p.Nonzero)
			if previous != nil {
				t.line("Прежняя начальная метка за 240 мс до передачи · %d/1000", p.Stale)
			}
		}
		if r.Ack {
			t.line("IPC %d · код %d · старт %t · блоков APO %d", r.Seq, r.Code, r.Started, r.Blocks)
		} else if r.Seq != 0 {
			t.line("IPC %d · ответа нет", r.Seq)
		}
		if r.Ack && r.Code == 0 {
			t.line("Совпадение /1000 · начало %d · речь %d · конец %d · отклонение %.1f мс · разрывов %d", m.Head.score, m.Voice.score, m.Tail.score, float64(m.Drift)/48, p.Gaps)
			t.line("Фрагменты речи по 100 мс · совпало %d из %d", m.Heard, m.Active)
		}
		if err != nil {
			return err
		}
		if !t.q.active() || (window != nil && t.q.recovery.Load() != window) {
			return errUSBSession
		}
		t.line("Фраза %d подтверждена в потоке микрофона", i+1)
		if i == 0 {
			window, err = t.waitUSB(ctx, r.Seq)
			if err != nil {
				return err
			}
		}
		previous = packet
	}
	return nil
}

// Observe the existing live quadRun. Neither the helper nor the microphone
// binding is restarted by this diagnostic. Never publish a dummy request to
// test a closed gate: a racing reconnect must not accidentally deliver it.
func (t *usbTrial) waitUSB(ctx context.Context, seq uint32) (*micWindow, error) {
	t.line("Ожидание отключения выбранного входа")
	t.step("unplug")
	begin := time.Now()
	timeout := time.NewTimer(90 * time.Second)
	defer timeout.Stop()
	tick := time.NewTicker(60 * time.Millisecond)
	defer tick.Stop()
	var lost, absent time.Time
	var seen time.Time
	blocked := 0
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-tick.C:
		case <-timeout.C:
			if lost.IsZero() {
				return nil, errors.New("Отключение выбранного входа не подтверждено за 90 с")
			}
			if t.q.status() == quadWarming {
				return nil, errors.New("Вход вернулся, но формат WASAPI не подтверждён за 90 с")
			}
			return nil, errors.New("Прежний вход Windows не восстановился за 90 с")
		}
		q := t.q
		if q.stopping.Load() || q.phase.Load() != quadReady {
			return nil, errUSBSession
		}
		q.mu.RLock()
		idle := q.box != nil && q.box.Seq.Load() == seq && q.box.Ack.Load() == seq
		q.mu.RUnlock()
		if !idle {
			return nil, errors.New("Во время ожидания изменилась очередь передачи")
		}
		now := time.Now()
		if lost.IsZero() {
			if q.status() != quadMissing || !usbAbsent(t.id) {
				absent = time.Time{}
				continue
			}
			if absent.IsZero() {
				absent = now
				continue
			}
			if now.Sub(absent) < 200*time.Millisecond {
				continue
			}
			lost = now
			timeout.Reset(90 * time.Second)
			t.line("Вход исчез из активных через %d мс от подсказки · передача заблокирована", lost.Sub(begin).Milliseconds())
			t.step("plug")
			continue
		}
		if q.status() == quadMissing {
			if !seen.IsZero() {
				t.line("Состояние входа снова изменилось")
				t.step("plug")
				seen = time.Time{}
			}
			continue
		}
		win := q.recovery.Load()
		if win == nil || win.Seen.Before(lost) {
			continue
		}
		if seen != win.Seen {
			seen = win.Seen
			blocked = 0
			t.line("Тот же вход активен через %d мс от подсказки подключения, включая действия пользователя", seen.Sub(lost).Milliseconds())
			t.step("warming")
		}
		if !q.active() {
			blocked++
			continue
		}
		if win.Ready.IsZero() {
			continue
		}
		duration := win.Ready.Sub(win.Seen)
		t.line("Проверка формата WASAPI успешна · ожидание %d мс · наблюдений закрытого доступа %d · очередь без новых команд", duration.Milliseconds(), blocked)
		if blocked == 0 || duration < micSettleTime {
			return nil, errors.New("Интервал восстановления не подтверждён")
		}
		return win, nil
	}
}

func (t *usbTrial) finish(err error) {
	out := &usbStatus{Run: t.run, Step: "done", Passed: err == nil, Done: true}
	if err == nil {
		t.line("УСПЕХ · тот же сеанс · до USB 1/1 · после USB 2/2")
	} else {
		t.line("Проверка не завершена · %s", err.Error())
	}
	t.line("Пороги /1000 · метки 550 · речь 500 · у 80%% фрагментов не ниже 400. Приём в игре не проверялся. Аудио не сохраняется.")
	out.Report = t.log.String()
	if !errors.Is(err, errUSBStop) {
		out.File = saveUSBReport(out.Report)
	}
	t.job.state.Store(out)
}
func saveUSBReport(text string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(home, "MorphWheels")
	if os.MkdirAll(dir, 0700) != nil {
		return ""
	}
	f, err := os.CreateTemp(dir, "MorphWheels-Client-A3.4-*.txt")
	if err != nil {
		return ""
	}
	_, err = f.WriteString("\ufeff" + text)
	if e := f.Close(); err != nil || e != nil {
		_ = os.Remove(f.Name())
		return ""
	}
	return f.Name()
}
