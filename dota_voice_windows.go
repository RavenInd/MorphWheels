package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/dotakeys"
	"github.com/gen2brain/wasapi"
	"golang.org/x/sys/windows"
)

// Treat inability to enumerate processes as busy, including the final recheck.
func dotaClosed() bool            { pid, known := dotaProcess(); return known && pid == 0 }
func dotaProcess() (uint32, bool) { return processNamed("dota2.exe") }
func processNamed(process string) (uint32, bool) {
	h, e := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if e != nil {
		return 0, false
	}
	defer windows.CloseHandle(h)
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	e = windows.Process32First(h, &p)
	for e == nil {
		if strings.EqualFold(windows.UTF16ToString(p.ExeFile[:]), process) {
			return p.ProcessID, true
		}
		e = windows.Process32Next(h, &p)
	}
	return 0, e == windows.ERROR_NO_MORE_FILES
}
func priorMic(previous string, ds []audio.Endpoint) audio.Endpoint {
	if previous == "" || previous == "#OS_Default_Device" {
		d, e := wasapi.DefaultDevice(wasapi.Capture, wasapi.Communications)
		if e != nil {
			return audio.Endpoint{}
		}
		previous = d.ID
	}
	var hit audio.Endpoint
	for _, d := range ds {
		if !d.Input || !(strings.EqualFold(d.Name, previous) || d.ID == previous) {
			continue
		}
		name := strings.ToLower(d.Name)
		if hit.ID != "" || strings.Contains(name, "cable") || strings.Contains(name, "voicemeeter") || strings.Contains(name, "stereo mix") || !clean(d.Name, 240) {
			return audio.Endpoint{}
		}
		hit = d
	}
	return hit
}

type voiceMode int

const (
	voiceEdit voiceMode = iota
	voicePrepare
	voiceCheck
)

func (s *Studio) changeDota(undo, first bool) (string, error) {
	return s.changeVoice(undo, first, voiceEdit, "")
}
func (s *Studio) changeVoice(undo, first bool, mode voiceMode, expectedID string) (string, error) {
	s.save.Lock()
	defer s.save.Unlock()
	if v := s.current.Load(); !undo && v != nil && (v.lib.Options.Direct || usesBoundMic(v.lib.Options)) {
		return "", errors.New("В прямом режиме используется текущий микрофон Dota")
	}
	if !undo && systemUsesCable() {
		return "", errors.New("Выбери наушники вместо CABLE Input в параметрах звука Windows")
	}
	if s.webOnly || s.keyPath != "" || s.leaving() {
		return "", errors.New("Открой обычную версию MorphWheels без параметров")
	}
	if !dotaClosed() {
		return "", errors.New("Сначала полностью закрой Dota 2, оставив Steam открытым")
	}
	dir, id, e := dotakeys.LocalConfig()
	if e != nil {
		return "", e
	}
	if mode != voiceEdit && (expectedID != id || dotakeys.ActiveSteamUser() != id) {
		return "", badVoice
	}
	file := backupFile(filepath.Dir(s.file), id)
	if previous := s.voiceSession.Load(); previous != nil && (previous.dir != dir || previous.id != id) {
		return "", errors.New("Сначала заверши MorphWheels для возврата микрофона предыдущего профиля")
	}
	v, e := findVoice(dir)
	if e != nil {
		return "", e
	}
	guard := func() bool {
		path, profile, err := dotakeys.LocalConfig()
		return !s.leaving() && s.ctx.Err() == nil && err == nil && profile == id && path == dir && dotaClosed()
	}
	if undo {
		_, liveErr := loadVoiceBackup(file)
		_, autoErr := loadVoiceBackup(file + ".auto")
		if liveErr != nil && (!os.IsNotExist(liveErr) || autoErr != nil) {
			return "", errors.New("Для текущего профиля нет сохранённого изменения")
		}
		if !askDialog("Вернуть прежнее устройство записи Dota 2 для профиля " + id + "? Другие настройки останутся прежними.") {
			return "Отменено", nil
		}
		if !guard() {
			return "", badVoice
		}
		if e = forgetAuto(file); e != nil {
			return "", e
		}
		if _, err := os.Lstat(file + ".ready"); err == nil {
			stage, ok := activeVoiceStage(s.file, id)
			if !ok || stage.clear() != nil {
				return "", badVoice
			}
		}
		if liveErr != nil {
			return "Автовыбор микрофона отключён", nil
		}
		if e = restoreVoice(v, file, guard); e != nil {
			return "", e
		}
		s.relay.Store(nil)
		s.voiceSession.Store(nil)
		return "Прежний параметр микрофона восстановлен", nil
	}
	o := s.current.Load().lib.Options
	if o.Output == "" {
		return "", errors.New("Сначала сохрани выход CABLE Input")
	}
	ds, e := audio.List()
	if e != nil {
		return "", e
	}
	cable, e := cableMic(ds, o.Output)
	if e != nil {
		return "", e
	}
	r := voiceBackup{Repeat: true, After: v.target(cable), Output: o.Output}
	if v.previous == r.After || v.previous == cable.ID || v.previous == cable.Name {
		if mode != voiceEdit {
			live, err := loadVoiceBackup(file)
			if mode != voiceCheck || err != nil || live.Temporary || !live.Repeat || live.Output != o.Output || live.After != r.After || !matchesVoice(v, live) || !guard() {
				return "", badVoice
			}
		}
		return "В конфиге уже выбран CABLE Output. Приём сигнала не проверен", nil
	}
	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		return "", errors.New("Ранее создана резервная копия. Проверь, какой микрофон выбран в Dota")
	}
	if first {
		if _, err := os.Lstat(file + ".asked"); !os.IsNotExist(err) {
			if mode != voiceEdit {
				return "", badVoice
			}
			return "", nil
		}
	}
	mic := priorMic(v.previous, ds)
	k := s.effective(o)
	allowed := func(name string) bool {
		_, used := s.current.Load().shortcuts[name]
		return validHot(name) && !strings.Contains(name, "+") && !used && name != k.TeamChat && name != k.AllChat
	}
	if allowed(k.TeamPTT) {
		r.Team = k.TeamPTT
	}
	if allowed(k.PartyPTT) {
		r.Party = k.PartyPTT
	}
	detail := "Обычный голос между клипами будет недоступен через кабель. Не удалось подобрать микрофон и PTT для передачи речи."
	if mic.ID != "" && (r.Team != "" || r.Party != "") {
		r.Mic = mic.ID
		detail = fmt.Sprintf("При ручном удержании PTT (%s) в активной Dota приложение будет передавать в кабель звук с устройства «%s». Этот сигнал могут слышать и другие приложения, использующие кабель. Авто-PTT не запускает эту передачу.", strings.TrimSpace(r.Team+" "+r.Party), mic.Name)
	}
	r = routeDetails(v, r)
	if mode != voiceEdit {
		if !first || undo || !repeatApproved(file, r) {
			return "", badVoice
		}
		if mode == voiceCheck {
			p, ok := activeVoiceStage(s.file, id)
			if !ok || !p.ready(r) || !guard() {
				return "", badVoice
			}
			return "CFG готов", nil
		}
		if e = s.startupVoice(dir, id, v, file, r); e != nil {
			return "", e
		}
		return "CFG подготовлен", nil
	}
	useCFG := false
	if o.Autostart && watcherEnabled(installedLauncher()) && dotakeys.ActiveSteamUser() == id {
		if t, err := steamTarget(); err == nil && t.id == id {
			useCFG = configuredVoiceExec(t)
		}
	}
	if first && repeatApproved(file, r) {
		if useCFG {
			return "CFG готов", s.startupVoice(dir, id, v, file, r)
		}
		if e = applyVoice(v, file, r, guard); e != nil {
			return "", e
		}
		s.trackVoice(dir, id, file)
		s.refreshRelay()
		return "CABLE Output включён до выхода из MorphWheels", nil
	}
	if first && s.background {
		return "", nil
	}
	prev := v.previous
	if prev == "" {
		prev = "по умолчанию"
	}
	msg := fmt.Sprintf("Настроить микрофон Dota 2? Бета · профиль %s\n\n%s → %s\n\n%s\n\nБудет настроен voice_device_override через заранее подготовленный CFG или напрямую в %s. CFG останется доступен для следующих запусков Steam, пока включён автовыбор. При выходе MorphWheels вернёт прежний вход, дождавшись закрытия Dota. При следующих запусках с теми же устройствами и кнопками кабель будет выбран снова. «Звук → Вернуть микрофон» отключает этот режим. Настройки Windows не изменятся.", id, prev, cable.Name, detail, filepath.Base(v.path))
	answer, err := windows.MessageBox(0, wide(msg), wide("MorphWheels · Настройка Dota 2"), 0x124)
	if err != nil {
		return "", err
	}
	if answer != 6 {
		if first {
			_ = writeAtomic(file+".asked", []byte("declined"))
		}
		return "Изменение микрофона пропущено", nil
	}
	if err := os.Remove(file + ".asked"); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if !guard() {
		return "", badVoice
	}
	if _, err := os.Lstat(file + ".ready"); err == nil {
		p, ok := activeVoiceStage(s.file, id)
		if !ok || p.clear() != nil {
			return "", badVoice
		}
	}
	if useCFG {
		raw, _ := json.Marshal(r)
		if err := writeAtomic(file+".auto", raw); err != nil {
			return "", err
		}
		if err := s.startupVoice(dir, id, v, file, r); err != nil {
			return "", err
		}
		return "CFG готов · можно запускать через Steam", nil
	}
	if err := os.Remove(file + ".auto"); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if e = applyVoice(v, file, r, guard); e != nil {
		return "", e
	}
	s.trackVoice(dir, id, file)
	s.refreshRelay()
	return "CABLE Output записан в конфиг. При следующем запуске проверь индикатор микрофона Dota 2", nil
}

// No stored voice samples. Recheck the profile, current config, explicit
// consent, output pair and the approved input on each game launch.
func (s *Studio) refreshRelay() {
	s.relay.Store(nil)
	if s.webOnly || s.keyPath != "" || s.quad.Load() != nil || usesBoundMic(s.current.Load().lib.Options) {
		return
	}
	dir, id, e := dotakeys.LocalConfig()
	if e != nil {
		return
	}
	record := backupFile(filepath.Dir(s.file), id)
	if s.game.Load() {
		activateStage(s.file)
	}
	r, e := loadVoiceBackup(record)
	if e == nil && r.Temporary && !s.pendingVoice() && !s.leaving() {
		s.trackVoice(dir, id, record)
	}
	if e != nil || r.Mic == "" || r.Output != s.current.Load().lib.Options.Output {
		return
	}
	v, e := findVoice(dir)
	if e != nil || !matchesVoice(v, r) {
		return
	}
	ds, e := audio.List()
	if e != nil {
		return
	}
	c, e := cableMic(ds, r.Output)
	if e != nil || r.Mic == c.ID || v.target(c) != r.After {
		return
	}
	for _, d := range ds {
		if d.Input && d.ID == r.Mic {
			s.relay.Store(&r)
			return
		}
	}
}

type manualPTT struct {
	key     uintptr
	front   uintptr
	stop    context.CancelFunc
	expires time.Time
	route   *voiceBackup
}

func (m *manualPTT) end() {
	if m.stop != nil {
		m.stop()
	}
	*m = manualPTT{}
}
func (m *manualPTT) change(a *app, v uintptr, down bool) {
	if !down {
		if v == m.key {
			m.end()
		}
		return
	}
	if m.key != 0 || a.st.exitMode.Load() == exitClosing || !a.st.game.Load() || a.st.paused.Load() || a.cancel != nil || a.trigger != "" {
		return
	}
	r := a.st.relay.Load()
	name := vkNames[v]
	if r == nil || !manualAllowed(r, a.active.lib.Options.Output, name, a.bindings.TeamPTT, a.bindings.PartyPTT) {
		return
	}
	if _, ok := a.active.shortcuts[name]; ok {
		return
	}
	front := user("GetForegroundWindow")
	if checkDota(front) != "" || !pressed(v) || !modifiersFree() {
		return
	}
	ctx, stop := context.WithTimeout(a.st.ctx, 90*time.Second)
	*m = manualPTT{v, front, stop, time.Now().Add(90 * time.Second), r}
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer stop()
		if e := audio.Forward(ctx, r.Mic, r.Output); e != nil && ctx.Err() == nil {
			a.st.note("Передача микрофона · " + e.Error())
		}
	}()
}
func (m *manualPTT) check(a *app) {
	if m.key != 0 && (!pressed(m.key) || user("GetForegroundWindow") != m.front || a.st.paused.Load() || a.st.relay.Load() != m.route || a.cancel != nil || time.Now().After(m.expires)) {
		m.end()
	}
}
