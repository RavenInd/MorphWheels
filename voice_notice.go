package main

import (
	"time"

	"example.com/gachiduo/internal/wheel"
)

type voiceNotice uint8

const (
	voiceAvailable voiceNotice = iota
	voiceLoading
	voiceSettling
	voiceChecking
	voiceReconnect
	voiceUnavailable
	voiceBusy
	voiceReadyAgain
)

// UI veto only. The helper still checks ownership and live audio blocks
// independently before sending anything, including after a foreground change.
func (a *app) voiceBlocked() voiceNotice {
	s := a.st
	if s.policyBusy.Load() {
		if r := s.policy.Load(); r != nil && r.Step == "restore_pending" {
			return voiceUnavailable
		}
		return voiceChecking
	}
	q := s.quad.Load()
	if q != a.wheelMic {
		return voiceUnavailable
	}
	if q == nil {
		// Direct, PipeWire and explicitly local playback have no SFX startup.
		if startQuad != nil && !s.webOnly && a.active.lib.Options.MuteHeadphones && wantsMic(a.active.lib.Options) {
			return voiceUnavailable
		}
		return voiceAvailable
	}
	switch q.status() {
	case quadMissing:
		return voiceReconnect
	case quadWarming, quadStarting:
		return voiceLoading
	}
	if !q.active() || !a.active.lib.Options.AutoPTT {
		return voiceUnavailable
	}
	phase, stats := q.discordPhase.Load(), q.captureStats.Load()
	switch phase {
	case discordSolo, discordJoin:
		if stats != (1 | 1<<8) {
			return voiceChecking
		}
	case discordRestartReady:
		if checkCaptureRoute(phase, stats) != nil {
			return voiceChecking
		}
	case discordRate:
		return voiceUnavailable
	case discordRestartWatch:
		if r := s.policy.Load(); r != nil && s.policyWait.Load() == nil && r.Step != "ready" && r.Step != "running" && !r.selectionRetry() {
			return voiceUnavailable
		}
		return voiceChecking
	case discordRestartReturn, discordRestartVerify, discordAmbiguous, discordPair, discordRecheck:
		return voiceChecking
	case discordWaiting, discordChatFirst, discordChatSolo, 0:
		return voiceSettling
	default:
		return voiceUnavailable
	}
	if a.release != nil || q.canSubmit() != nil {
		return voiceBusy
	}
	return voiceAvailable
}

// A notification has a hotkey and a timeout but no gesture, selected
// sector, random pick, playback request, cooldown or automatic replay.
func (a *app) showVoiceNotice(reason voiceNotice) {
	a.voiceHold = reason
	a.quickMode = false
	a.quickAt = time.Now()
	a.g = wheel.Gesture{}
	a.dirty = true
	if q := a.wheelMic; q != nil && a.st.quad.Load() == q && q.active() {
		q.discordSkips.Add(1)

		// A loading hint is not a playback error. Leave the last clip
		// and any real MW12 failure untouched in the diagnostic report.
		a.requestRouteCheck(q, q.discordPhase.Load())
	}
}

func (a *app) requestRouteCheck(q *quadRun, phase uint32) *policyReport {
	r := a.st.policy.Load()
	if phase == discordRestartWatch && !a.st.policyBusy.Load() && a.active.lib.Options.AutoPTT && q.active() && r != nil && r.selectionRetry() {
		// A fresh check only. Never retain the clip or PTT.
		q.retrySelection.Store(true)
	}
	return r
}

func (a *app) dismissNotice() {
	a.voiceHold = voiceAvailable
	a.wheelMic = nil
	a.g = wheel.Gesture{}
	a.trigger = ""
	a.quickMode = false
	a.dirty = true
}

func (a *app) refreshVoiceNotice(now time.Time) {
	if a.st == nil || a.trigger == "" || a.active == nil || a.active.wheels()[a.selected].channel() != wheel.Sound {
		return
	}
	if a.voiceHold == voiceAvailable && a.wheelMic == nil && a.st.quad.Load() == nil && !a.st.policyBusy.Load() {
		return
	}
	next := a.voiceBlocked()
	if a.voiceHold == voiceAvailable {
		if next != voiceAvailable {
			a.showVoiceNotice(next)
		}
		return
	}
	if now.Sub(a.quickAt) >= wheel.Timeout {
		a.dismissNotice()
		return
	}
	if next == voiceAvailable {
		next = voiceReadyAgain
	}
	if a.voiceHold != next {
		a.voiceHold = next
		a.dirty = true
	}
}

func (v voiceNotice) caption(en bool) (string, string) {
	if en {
		switch v {
		case voiceUnavailable:
			return "Mic unavailable", "Check Audio in MorphWheels"
		case voiceReconnect:
			return "Microphone disconnected", "Reconnect your microphone"
		case voiceReadyAgain:
			return "Phrases ready", "Release and press again"
		case voiceBusy:
			return "Finishing playback…", "Try again in a moment"
		case voiceChecking:
			return "Loading phrases…", "Verifying the audio route"
		case voiceSettling:
			return "Loading phrases…", "Waiting for Dota to open the mic"
		default:
			return "Loading phrases…", "Connecting the microphone"
		}
	}
	switch v {
	case voiceUnavailable:
		return "Микрофон недоступен", "Проверь раздел «Звук» в MorphWheels"
	case voiceReconnect:
		return "Микрофон отключён", "Подключи микрофон заново"
	case voiceReadyAgain:
		return "Фразы готовы", "Отпусти клавишу и нажми снова"
	case voiceBusy:
		return "Фраза завершается…", "Попробуй ещё раз через секунду"
	case voiceChecking:
		return "Загрузка фраз…", "Проверяем маршрут звука"
	case voiceSettling:
		return "Загрузка фраз…", "Ждём подключения микрофона в Dota"
	default:
		return "Загрузка фраз…", "Подключаем микрофон"
	}
}
