package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/sessionipc"
)

const (
	quadMagic    = sessionipc.Magic
	quadStarting = sessionipc.Starting
	quadReady    = sessionipc.Ready
	quadClosing  = sessionipc.Closing
	quadClosed   = sessionipc.Closed
	quadFailed   = sessionipc.Failed
)

type quadBox = sessionipc.Box
type probeReceipt = sessionipc.Receipt

type quadRun struct {
	armSeq             atomic.Uint32
	resetWatch         atomic.Bool
	retrySelection     atomic.Bool
	input              atomic.Pointer[audio.Endpoint]
	phase              atomic.Uint32
	discordPhase       atomic.Uint32
	captureStats       atomic.Uint32
	discordAmbiguities atomic.Uint32
	discordRestored    atomic.Uint32
	discordSkips       atomic.Uint32
	micState           atomic.Uint32
	recovery           atomic.Pointer[micWindow]
	stopping           atomic.Bool
	mu                 sync.RWMutex // do not release the mapping while a clip still uses it
	box                *quadBox
}

var configuredMic = func() string { return "" }
var checkEffect func(context.Context) error
var startQuad func(*Studio, *quadRun, string) error

func (s *Studio) quadStatus() uint32 {
	if q := s.quad.Load(); q != nil {
		return q.status()
	}
	return 0
}

// The heartbeat owns the box lifetime. The UI only reads this cached phase.
func (q *quadRun) syncDiscord(b *quadBox) {
	if q.resetWatch.Load() {
		b.Discord.Store(0)
		q.captureStats.Store(0)
		q.discordPhase.Store(discordAmbiguous)
		if b.DiscordPhase.Load() == 0 {
			q.resetWatch.Store(false)
		}
		return
	}
	if !q.active() {
		b.Discord.Store(0)
		q.captureStats.Store(0)
		q.discordPhase.Store(0)
		return
	}
	b.Discord.Store(1)
	phase := b.DiscordPhase.Load()
	q.captureStats.Store(b.CaptureStats.Load())
	if q.discordPhase.Swap(phase) != phase {
		switch phase {
		case discordAmbiguous:
			q.discordAmbiguities.Add(1)
		case discordRestartReady:
			q.discordRestored.Add(1)
		}
	}
}

// Subset of voice::DiscordPhase. These hints only veto a selection.
// The helper independently validates every real transfer.
const (
	discordWaiting        uint32 = 1
	discordSolo           uint32 = 2
	discordChatSolo       uint32 = 9
	discordJoin           uint32 = 3
	discordPair           uint32 = 4
	discordReady          uint32 = 5
	discordChatFirst      uint32 = 10
	discordReadyChatFirst uint32 = 11
	discordAmbiguous      uint32 = 6
	discordBlocked        uint32 = 7
	discordRate           uint32 = 8
	discordRecheck        uint32 = 12
	discordPaused         uint32 = 13
	discordRecovered      uint32 = 14
	discordRestartWatch   uint32 = 15
	discordRestartReturn  uint32 = 16
	discordRestartVerify  uint32 = 17
	discordRestartReady   uint32 = 18
)

func (q *quadRun) discordHold() error {
	return checkCaptureRoute(q.discordPhase.Load(), q.captureStats.Load())
}

func checkCaptureRoute(phase, stats uint32) error {
	switch phase {
	case discordPair, discordRecheck, discordRestartVerify:
		return quadProblem(13)
	case discordAmbiguous, discordRestartWatch, discordRestartReturn:
		return quadProblem(12)
	case discordPaused:
		return quadProblem(15)
	case discordBlocked:
		// A lost watcher clears the counts. Zero here cannot establish
		// that Dota is the only recorder.
		return quadProblem(14)
	case discordReady, discordReadyChatFirst, discordRecovered:
		// A pre-D17 helper may have inferred a shared route from join order.
		return quadProblem(12)
	}
	sessions, effects := stats&255, (stats>>8)&255
	if phase == discordRestartReady {
		if sessions < 2 || effects == 0 || effects > sessions || (effects > 1) != (stats&(1<<16) != 0) {
			return quadProblem(14)
		}
	} else if sessions > 1 || effects > 1 {
		return quadProblem(14)
	}
	return nil
}

func (s *Studio) routeCounters() map[string]uint32 {
	if q := s.quad.Load(); q != nil {
		stats := q.captureStats.Load()
		return map[string]uint32{"sessions": stats & 255, "effects": (stats >> 8) & 255, "targeted": (stats >> 16) & 1, "phase": q.discordPhase.Load(), "ambiguous": q.discordAmbiguities.Load(), "recovered": q.discordRestored.Load(), "skippedBeforePTT": q.discordSkips.Load()}
	}
	return nil
}

// Keep the displayed shared-route state subject to the same vetoes as
// clip selection. A historical worker result cannot grant readiness.
func (s *Studio) sharedRouteReady() bool {
	q := s.quad.Load()
	return !s.policyBusy.Load() && q != nil && q.active() && q.discordPhase.Load() == discordRestartReady &&
		checkCaptureRoute(discordRestartReady, q.captureStats.Load()) == nil
}

func (s *Studio) discordStatus() uint32 {
	if q := s.quad.Load(); q != nil && q.active() {
		return q.discordPhase.Load()
	}
	return 0
}

func (s *Studio) sessionInput() string {
	if q := s.quad.Load(); q != nil {
		if d := q.input.Load(); d != nil {
			return d.Name
		}
	}
	return configuredMic()
}
func (s *Studio) setQuad(action string) error {
	if s.webOnly || startQuad == nil {
		return errors.New("Нужна настольная версия MorphWheels для Windows")
	}
	if action == "stop" {
		if q := s.quad.Load(); q != nil {
			q.stopping.Store(true)
			q.phase.Store(quadClosing)
			s.stopAll()
		}
		return nil
	}
	if action == "check" {
		if checkEffect == nil || s.keyPath != "" || s.leaving() || configuredMic() == "" {
			return errors.New("Сначала настрой микрофон через меню «Пуск»")
		}
		if !s.configuring.CompareAndSwap(false, true) {
			return errors.New("Уже открыт запрос на изменение микрофона")
		}
		defer s.configuring.Store(false)
		if s.game.Load() || s.playing.Load() || !dotaClosed() {
			return errors.New("Для проверки закрой Dota 2 и останови воспроизведение")
		}
		if q := s.quad.Load(); q != nil && !q.active() {
			return errors.New("Дождись подключения микрофона в разделе «Звук»")
		}
		ctx, cancel := context.WithTimeout(s.ctx, 8*time.Second)
		defer cancel()
		return checkEffect(ctx)
	}
	if action != "start" {
		return errors.New("Неизвестное действие")
	}
	if !s.configuring.CompareAndSwap(false, true) {
		return errors.New("Уже открыт запрос на изменение микрофона")
	}
	defer s.configuring.Store(false)
	if action == "start" {
		if s.cableWarning.Load() || s.pendingVoice() || s.relay.Load() != nil {
			return errors.New("Сначала заверши прежнюю настройку звука")
		}
		lib := s.current.Load()
		if !lib.lib.Options.AutoPTT {
			return errors.New("Для передачи фраз включи авто-PTT в разделе «Чат и PTT»")
		}
		k := s.effective(lib.lib.Options)
		if k.TeamPTT == "" || !validVoiceKey(lib, k.TeamPTT, k.PartyPTT, k.TeamChat, k.AllChat) {
			return errors.New("Назначь свободную кнопку «PTT команды» в настройках MorphWheels и Dota 2")
		}
	}
	q := new(quadRun)
	s.quadMessage.Store("")
	s.micFailure.Store(nil)
	q.phase.Store(quadStarting)
	if !s.quad.CompareAndSwap(nil, q) {
		return errors.New("Сеанс уже запущен")
	}
	s.stopAll()
	go func() {
		err := startQuad(s, q, action)
		q.stopping.Store(true)
		s.stopAll()
		if err != nil {
			message := err.Error()
			s.micFailure.Store(&message)
			s.note(message)
			s.quadMessage.Store(message)
		} else {
			s.quadMessage.Store("Сеанс завершён")
		}
		s.quad.CompareAndSwap(q, nil)
	}()
	return nil
}

func (s *Studio) micAvailable() bool {
	q := s.quad.Load()
	return q != nil && q.active()
}

func (q *quadRun) active() bool {
	return !q.stopping.Load() && q.status() == quadReady
}
func (q *quadRun) play(ctx context.Context, _ audio.Route, pcm []byte) error {
	return q.send(ctx, pcm, nil)
}
func (q *quadRun) send(ctx context.Context, pcm []byte, cue func()) error {
	return q.transfer(ctx, pcm, cue, nil)
}

// A local diagnostic is bound to this sequence only. The helper derives the
// only permitted receiver from its verified parent handle, never from the IPC.
// Check before charging the cooldown or pressing PTT. Never wait for a
// previous transfer on the input loop. This is not a reservation, so the
// sender must repeat the check under the write lock after the pre-roll.
func (q *quadRun) canSubmit() error {
	if !q.mu.TryRLock() {
		return errors.New("Микрофон занят")
	}
	defer q.mu.RUnlock()
	return q.checkSlotLocked()
}

func (q *quadRun) checkSlotLocked() error {
	b := q.box
	if !q.active() || !b.ReadyToWrite() {
		return errors.New("Сеанс микрофона завершён")
	}
	if b.Seq.Load() != b.Ack.Load() {
		return errors.New("Микрофон ещё завершает предыдущую фразу")
	}
	return nil
}

func (q *quadRun) transfer(ctx context.Context, pcm []byte, cue func(), probe *probeReceipt) error {
	if !q.mu.TryLock() {
		return errors.New("Микрофон занят")
	}
	defer q.mu.Unlock()
	if err := q.checkSlotLocked(); err != nil {
		return err
	}
	b := q.box
	if !sessionipc.ValidSize(len(pcm)) {
		return errors.New("Неверный размер клипа")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	seq := b.Publish(pcm, probe != nil)
	if seq == 0 {
		return errors.New("Сеанс микрофона недоступен")
	}
	if probe != nil {
		*probe = probeReceipt{Seq: seq}
	}
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			b.Cancel.Store(seq)
			return ctx.Err()
		case <-tick.C:
			if !q.active() || !b.ReadyToWrite() {
				b.Cancel.Store(seq)
				return errors.New("Сеанс микрофона остановлен")
			}
			receipt := b.Poll(seq)
			if cue != nil && receipt.CanMonitor() && ctx.Err() == nil {
				cue()
				cue = nil
			}
			if receipt.Ack {
				if probe != nil {
					*probe = receipt
				}
				if receipt.Complete() {
					return nil
				}
				return quadProblem(receipt.Code)
			}
		}
	}
}

const discordConflict = "Discord использует выбранный микрофон. Для одновременной работы выбери другой вход в Discord"

func quadProblem(code uint32) error {
	switch code {
	case 11:
		return routeFail("MW11", "Discord использует микрофон. Для отдельной проверки закрой голосовой чат", false)
	case 12:
		return routeFail("MW12", "Маршрут пока не подтверждён. Проверь микрофон в разделе «Дополнительно → Звук»", false)
	case 13:
		return routeFail("MW13", "Проверяем маршрут. Выбери фразу заново после проверки", false)
	case 15:
		return routeFail("MW15", "Передача приостановлена. Проверь Mute и дождись повторной проверки", false)
	case 14:
		return routeFail("MW14", "Совместный режим недоступен. Проверь сеансы и частоту входа в разделе «Звук»", false)
	}
	reasons := []string{
		"Эффект не подтвердил обработку звука",
		"Окно Dota 2 потеряло фокус",
		"Dota 2 не открыла выбранный микрофон. Проверь вход и клавишу командного чата",
		"Несколько сеансов записи. Закрой другие приложения с микрофоном",
		"Микрофон использует другое приложение. Проверь вход в Dota 2",
		"Микрофон заглушён или громкость на нуле",
		"Эффект микрофона сообщил об ошибке",
		"Dota открыла вход, но эффект не подключился",
		"Аудиопоток прервался до конца фразы",
		"Передача отменена",
		"Не удалось проверить сеанс записи микрофона",
	}
	if code >= uint32(len(reasons)) {
		code = 0
	}
	return routeFail(fmt.Sprintf("MW%02d", code), reasons[code], false)
}
