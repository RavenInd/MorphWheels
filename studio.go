package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/board"
	"example.com/gachiduo/internal/dotakeys"
	"example.com/gachiduo/internal/render"
	"example.com/gachiduo/internal/wheel"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed web/*
var ui embed.FS

type Studio struct {
	policy        atomic.Pointer[policyReport]
	policyBusy    atomic.Bool
	gamePID       atomic.Uint32
	lastPlacement atomic.Pointer[placementReport]
	quad          atomic.Pointer[quadRun]
	usb           atomic.Pointer[usbJob]
	quadMessage   atomic.Value
	micFailure    atomic.Pointer[string]
	drawStats     frameStats
	logbook       logbook
	gate          *matchGate
	finishOnce    sync.Once
	voiceSession  atomic.Pointer[voiceSession]
	exitMode      atomic.Int32
	background    bool
	webOnly       bool
	relay         atomic.Pointer[voiceBackup]
	configuring   atomic.Bool
	cableWarning  atomic.Bool

	current                                atomic.Pointer[session]
	bindings                               atomic.Pointer[dotakeys.Keys]
	paused, game, ready, playing, stopping atomic.Bool
	chatResult, voiceResult                atomic.Value
	lastClip                               atomic.Pointer[clipReport]
	message, issue                         atomic.Value
	file, host, token, url, keyPath        string
	save                                   sync.Mutex
	exit                                   context.CancelFunc
	ctx                                    context.Context
	testMu                                 sync.Mutex
	endTest                                context.CancelFunc
	testSerial                             int
	testWG                                 sync.WaitGroup
	virtual                                string
}

func (s *Studio) note(v string) {
	if s.english() {
		v = englishStatus(v)
	}
	s.message.Store(v)
}

// Keep the last outcome of each channel in memory only. Never store phrase content here.
func (s *Studio) outcome(key wheel.Key, detail string) {
	if s.english() {
		detail = englishStatus(detail)
	}
	stamp := time.Now().Format("15:04:05") + "  ·  " + detail
	if key == wheel.Sound {
		s.voiceResult.Store(stamp)
	} else {
		s.chatResult.Store(stamp)
	}
}
func (s *Studio) stopTest() {
	if j := s.usb.Load(); j != nil && !j.state.Load().Done {
		j.cancel(errUSBStop)
	}
	s.testMu.Lock()
	defer s.testMu.Unlock()
	if s.endTest != nil {
		s.endTest()
		s.endTest = nil
	}
	s.testSerial++
}
func (s *Studio) stopAll() { s.stopping.Store(true); s.stopTest() }
func (s *Studio) pause(p bool) {
	s.paused.Store(p)
	if p {
		s.stopAll()
	}
}
func (s *Studio) detect() {
	k, e := dotakeys.Detect(s.keyPath)
	s.bindings.Store(&k)
	if e != nil {
		s.note("Нет сохранённых биндов Dota. Их можно указать вручную в настройках.")
	}
}
func (s *Studio) effective(o Preferences) dotakeys.Keys {
	return withDefaults(*s.bindings.Load(), o)
}
func (s *Studio) status() any {
	active := s.current.Load()
	keys := s.bindings.Load()
	match := s.matchStatus()
	if active.lib.Options.Language == "en" {
		match = englishStatus(match)
	}
	return map[string]any{"SessionInput": s.sessionInput(), "Quad": s.quadStatus(), "DiscordPhase": s.discordStatus(), "CaptureRoute": s.routeCounters(), "LastClip": s.lastClip.Load(), "AutoCycle": s.policy.Load(), "QuadRunning": s.quad.Load() != nil, "QuadMessage": s.quadMessage.Load(), "TeamVoice": s.effective(active.lib.Options).TeamPTT, "CableWarning": s.cableWarning.Load(), "Match": match, "Waiting": s.waiting(), "ManagedVoice": s.pendingVoice(), "Relay": s.relay.Load() != nil, "Suggested": recommend(active, *keys), "OS": runtime.GOOS, "Version": version + ".29", "ChatResult": s.chatResult.Load(), "VoiceResult": s.voiceResult.Load(), "Ready": s.ready.Load(), "Game": s.game.Load(), "Paused": s.paused.Load(), "Playing": s.playing.Load(), "Note": s.message.Load(), "Problem": s.issue.Load(), "Keys": keys, "Revision": active.lib.Revision, "Virtual": s.virtual != ""}
}
func (s *Studio) store(l Library) error {
	s.save.Lock()
	defer s.save.Unlock()
	old := s.current.Load().lib
	if q := s.quad.Load(); q != nil && (l.Options.SessionMic != old.Options.SessionMic || old.Options.AutoPTT && !l.Options.AutoPTT) {
		return errors.New("Сначала отключи микрофон в разделе «Звук»")
	}
	if l.Revision != old.Revision {
		return errRevision
	}
	if !l.Options.InputConfirmed && !(activePreset(old.Options) && activePreset(l.Options)) && (l.Options.AutoPTT || l.Options.LocalPTT || l.Options.TextMode == "send") {
		return errors.New("Подтверди автоматический ввод в разделе «Чат и PTT»")
	}
	if runtime.GOOS == "windows" && l.Options.Direct && (!old.Options.Direct || old.Options.CaptureID != l.Options.CaptureID) && !directStatus(l.Options.CaptureID).Authorized {
		return errors.New("Для этого микрофона не подключён APO. Выбери локальное воспроизведение")
	}
	if l.Options.Direct && !old.Options.Direct && s.pendingVoice() {
		return errors.New("Сначала верни микрофон в разделе «Звук»")
	}
	if runtime.GOOS != "linux" && l.Options.Virtual {
		return errors.New("Используй локальное воспроизведение")
	}
	l.Revision++
	next, err := compileExisting(l, old.Packs)
	if err != nil {
		return err
	}
	o := l.Options
	if o.TextMode == "send" || o.AutoPTT {
		if err := checkBinds(next, s.effective(o)); err != nil {
			return err
		}
	}
	var undo func() error
	if old.Options.Autostart != o.Autostart {
		undo, err = applyStartup(o.Autostart)
		if err != nil {
			return err
		}
	}
	if err := saveLibrary(s.file, l); err != nil {
		if undo != nil {
			return errors.Join(err, undo())
		}
		return err
	}
	s.stopAll()
	s.current.Store(next)
	s.note("Изменения сохранены")
	if !o.ManualSession && (old.Options.ManualSession || old.Options.Direct != o.Direct || old.Options.Output != o.Output || old.Options.SessionMic != o.SessionMic || old.Options.VoiceKey != o.VoiceKey || !old.Options.AutoPTT && o.AutoPTT) && s.quad.Load() == nil && dotaClosed() {
		s.autoMic()
	}
	return nil
}
func response(w http.ResponseWriter, data any, e error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if e != nil {
		w.WriteHeader(400)
		data = map[string]string{"error": e.Error()}
	}
	json.NewEncoder(w).Encode(data)
}
func parseJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("Не удалось прочитать данные · %w", err)
	}
	return endJSON(dec, nil)
}
func (s *Studio) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; media-src 'self' blob: data:; img-src 'self' data:; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'none'")
	origins := r.Header.Values("Origin")
	if r.Host != s.host || len(origins) > 1 || len(origins) == 1 && origins[0] != "http://"+s.host {
		http.Error(w, "Forbidden", 403)
		return
	}
	path := r.URL.Path
	if path == "/gsi" {
		s.gate.receive(w, r)
		return
	}
	if r.Method == "GET" {
		typ := map[string]string{"/": "text/html", "/style.css": "text/css", "/mark.svg": "image/svg+xml", "/icon.svg": "image/svg+xml", "/Manrope_400Regular.ttf": "font/ttf", "/Manrope_700Bold.ttf": "font/ttf", "/app.js": "text/javascript", "/bindings.js": "text/javascript", "/integration.js": "text/javascript"}[path]
		if typ == "" {
			http.NotFound(w, r)
			return
		}
		if path == "/" {
			path = "/index.html"
		}
		var b []byte
		if s.english() && (typ == "text/html" || typ == "text/javascript") {
			b = englishAssets()[path]
		}
		if b == nil {
			b, _ = ui.ReadFile("web" + path)
		}
		w.Header().Set("Content-Type", typ+"; charset=utf-8")
		w.Write(b)
		return
	}
	tokens := r.Header.Values("X-GachiDuo")
	if r.Method != "POST" || s.token == "" || len(tokens) != 1 || subtle.ConstantTimeCompare([]byte(tokens[0]), []byte(s.token)) != 1 {
		http.Error(w, "Forbidden", 403)
		return
	}
	switch path {
	case "/save-editor", "/validate":
		r.Body = http.MaxBytesReader(w, r.Body, maxLibrary)
	case "/decode": // The extension-specific reader below checks one byte beyond the limit.
	default:
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	}
	out := func(data any, e error) { data, e = s.localResponse(path, data, e); response(w, data, e) }
	var err error
	if s.leaving() && path != "/state" && path != "/status" && path != "/stop" && path != "/exit" && path != "/exit-now" && path != "/resume-session" && path != "/pause" {
		out(nil, errors.New("Сначала отмени отложенный выход"))
		return
	}
	switch path {
	case "/export-pack", "/diagnostic":
		var arg struct{ Revision int }
		if e := parseJSON(r, &arg); e != nil {
			out(nil, e)
			return
		}
		out(s.export(path == "/diagnostic", arg.Revision))
		return
	case "/usb-test":
		var req struct {
			Action string
			Run    int64
		}
		if e := parseJSON(r, &req); e != nil {
			out(nil, e)
			return
		}
		out(s.usbAction(req.Action, req.Run))
		return
	case "/quad":
		var req struct{ Action string }
		if e := parseJSON(r, &req); e != nil {
			out(nil, e)
			return
		}
		out(true, s.setQuad(req.Action))
		return
	case "/direct-status":
		var a struct{ ID string }
		if e := parseJSON(r, &a); e != nil {
			out(nil, e)
			return
		}
		if len(a.ID) > 100 || a.ID != "" && !captureID.MatchString(a.ID) {
			out(nil, errors.New("Неверный вход"))
			return
		}
		out(directStatus(a.ID), nil)
		return
	case "/sound-settings":
		if s.webOnly || !s.cableWarning.Load() {
			out(nil, errors.New("Проверь системный выход в настройках звука"))
			return
		}
		out(true, openSoundSettings())
		return
	case "/state":
		out(editorState(s.current.Load().lib), nil)
		return
	case "/clip", "/pack-file":
		if err := s.editorMedia(w, r); err != nil {
			out(nil, err)
		}
		return
	case "/status":
		out(s.status(), nil)
		return
	case "/stock-options":
		var a struct {
			Revision int
			Options  Preferences
		}
		if err = parseJSON(r, &a); err != nil {
			out(nil, err)
			return
		}
		out(s.setStockOptions(a.Revision, a.Options))
		return
	case "/restore-defaults":
		var a struct{ Revision int }
		if err = parseJSON(r, &a); err != nil {
			out(nil, err)
			return
		}
		out(s.restoreStock(a.Revision))
		return
	case "/steam-mode":
		out(steamLinkStatus(), nil)
		return
	case "/steam-before":
		out(s.toggleSteam(steamBefore))
		return
	case "/steam-detach":
		out(s.toggleSteam(steamDetach))
		return
	case "/steam-setup":
		out(s.repairSteam())
		return
	case "/play":
		// Waiting for a USB device must not prevent launching the game.
		switch s.quadStatus() {
		case 0, quadReady, quadMissing, quadWarming:
		default:
			out(nil, errors.New("Проверь подключение микрофона в разделе «Звук»"))
			return
		}
		if s.webOnly || s.gate == nil || s.gate.problem != "" || s.configuring.Load() {
			out(nil, errors.New("Проверь настройку GSI в разделе «Дополнительно»"))
			return
		}
		out("Запускаем Dota 2", launchDota())
		return
	case "/restart-command":
		out(s.restartCommand(), nil)
		return
	case "/devices":
		out(audio.List())
		return
	case "/dota-input", "/dota-restore", "/dota-suggest":
		if !s.configuring.CompareAndSwap(false, true) {
			out(nil, errors.New("Уже открыт запрос на изменение микрофона"))
			return
		}
		defer s.configuring.Store(false)
		if s.quad.Load() != nil {
			out(nil, errors.New("Сначала отключи микрофон MorphWheels"))
			return
		}
		message, err := s.changeDota(path == "/dota-restore", path == "/dota-suggest")
		if err == nil && message != "" {
			s.note(message)
		}
		out(message, err)
		return
	case "/rescan":
		s.detect()
		out(s.status(), nil)
		return
	case "/adjust":
		var a adjustment
		if err = parseJSON(r, &a); err == nil {
			err = s.adjust(a)
		}
		out(a.Revision+1, err)
		return
	case "/save-editor":
		var l Library
		reader := editorReader(r.Body)
		reader.editorIDs = true
		err = endJSON(reader.Decoder, reader.library(&l))
		if err == nil {
			err = resolveEditor(&l, s.current.Load().lib)
		}
		if err == nil {
			err = s.store(l)
		}
		if err != nil {
			out(nil, err)
			return
		}
		l.Revision++
		out(editorState(l), nil)
		return
	case "/validate":
		var p Profile
		reader := editorReader(r.Body)
		if err = endJSON(reader.Decoder, reader.profile(&p)); err == nil {
			_, err = validProfile(p)
		}
	case "/decode":
		ext := strings.ToLower(r.URL.Query().Get("ext"))
		limit := audio.MaxFile
		if ext == ".md" {
			limit = 1 << 20
		}
		b, e := io.ReadAll(io.LimitReader(r.Body, int64(limit)+1))
		if e != nil || len(b) > limit {
			err = errors.New("Файл превышает лимит размера")
			break
		}
		if ext == ".md" {
			out(board.Text(b))
			return
		}
		pcm, e := audio.Decode(b, ext)
		if e != nil {
			err = e
			break
		}
		out(audio.Wave(pcm), nil)
		return
	case "/pause":
		s.pause(!s.paused.Load())
	case "/stop":
		s.stopAll()
	case "/test":
		var spec struct{ Output, Mic string }
		if err = parseJSON(r, &spec); err == nil {
			err = s.testRoute(spec.Output, spec.Mic)
		}
	case "/resume-session":
		out(s.resumeSession(), nil)
		return
	case "/exit", "/exit-now":
		out(s.requestExit(path == "/exit-now"))
		return
	default:
		http.NotFound(w, r)
		return
	}
	out(true, err)
}

func (s *Studio) testRoute(output, mic string) error {
	if s.game.Load() || s.playing.Load() {
		return errors.New("Перед проверкой останови клип и закрой Dota 2")
	}
	if output == "@virtual" {
		output = s.virtual
		if output == "" {
			return errors.New("Виртуальный вход ещё не запущен")
		}
	}
	route := audio.Route{Output: output, Mic: mic}
	if e := route.Check(); e != nil {
		return e
	}
	s.stopTest()
	s.testMu.Lock()
	defer s.testMu.Unlock()
	ctx, cancel := context.WithTimeout(s.ctx, 6*time.Second)
	s.endTest = cancel
	id := s.testSerial
	s.testWG.Add(1)
	s.note("Тест звука · 3 секунды")
	go func() {
		defer s.testWG.Done()
		defer cancel()
		samples := make([]byte, 3*audio.Rate*2)
		for i := 0; i < audio.Rate/5; i++ {
			x := float64(i) / audio.Rate
			v := int16(2800 * math.Sin(2*math.Pi*440*x) * math.Sin(math.Pi*5*x))
			samples[2*i] = byte(v)
			samples[2*i+1] = byte(v >> 8)
		}
		e := audio.Play(ctx, route, samples)
		s.testMu.Lock()
		defer s.testMu.Unlock()
		if s.testSerial == id {
			s.endTest = nil
			if e != nil {
				s.note("Проверка звука · " + e.Error())
			} else {
				s.note("Проверка звука завершена.")
			}
		}
	}()
	return nil
}

func runStudio(parent context.Context, background, webOnly bool, keyPath string, play, join bool) error {
	dir, e := os.UserConfigDir()
	if e != nil {
		return e
	}
	dir = filepath.Join(dir, "GachiDuo")
	if webOnly {
		if tmp := os.Getenv("GD_TEST_DIR"); tmp != "" {
			dir = tmp
		}
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:47381")
	if e != nil {
		data, err := os.ReadFile(filepath.Join(dir, "active"))
		if err == nil && strings.HasPrefix(string(data), "http://127.0.0.1:47381/#") && len(data) == len("http://127.0.0.1:47381/#")+48 {
			if _, err := hex.DecodeString(string(data[len(data)-48:])); err == nil {
				if play {
					if g := initMatchGate(); g == nil || g.problem != "" {
						return fmt.Errorf("Проверь настройку GSI в MorphWheels")
					}
					return launchDota()
				}
				if !background {
					return reopenPanel(string(data))
				}
				return nil
			}
		}
		return fmt.Errorf("Локальный порт 47381 занят")
	}
	defer ln.Close()
	ctx, quit := context.WithCancel(parent)
	defer quit()
	s := &Studio{background: background, webOnly: webOnly, ctx: ctx, exit: quit, file: filepath.Join(dir, "library.json"), host: ln.Addr().String(), keyPath: keyPath}
	key := make([]byte, 24)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	s.token = hex.EncodeToString(key)
	s.url = "http://" + s.host + "/#" + s.token
	if err := writeAtomic(filepath.Join(dir, "active"), []byte(s.url)); err != nil {
		return err
	}
	defer os.Remove(filepath.Join(dir, "active"))
	// Windows paints the native loading state while we read the library.
	// The bound listener queues navigation until the studio is initialized.
	earlyPanel := runtime.GOOS == "windows" && !webOnly && !background && !play && !join
	if earlyPanel {
		if err := openPanel(s.url); err != nil {
			return err
		}
	}
	session, e := loadLibrary(s.file)
	if e != nil {
		if _, err := os.Stat(s.file + ".bak"); err != nil {
			return fmt.Errorf("Повреждён library.json. Исходные данные сохранены. %w", e)
		}
		session, e = loadLibrary(s.file + ".bak")
		if e != nil {
			return e
		}
		if err := os.Rename(s.file, fmt.Sprintf("%s.damaged-%d", s.file, time.Now().UnixNano())); err != nil {
			return err
		}
		if err := saveLibrary(s.file, session.lib); err != nil {
			return err
		}
		s.note("Восстановлена предыдущая запись")
	}
	s.detect()
	if session.lib.StockVersion < stockVersion || session.lib.retiredStock {
		// Also cover direct launches after an interrupted installation.
		err := serviceLibrary(s.file, false)
		if err == nil {
			updated, readErr := loadLibrary(s.file)
			if readErr != nil {
				return readErr
			}
			session = updated
		}
		if err != nil {
			s.issue.Store("Не удалось обновить стандартные паки. " + err.Error())
		}
	}
	if runtime.GOOS == "linux" && !webOnly {
		// Installation can set up login before the first library.json exists.
		st, err := os.Lstat(filepath.Join(filepath.Dir(dir), "autostart", "io.gachiduo.WheelLab.desktop"))
		session.lib.Options.Autostart = err == nil && st.Mode().IsRegular()
	}
	if runtime.GOOS == "windows" && !webOnly {
		if systemUsesCable() {
			s.cableWarning.Store(true)
		}
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					s.cableWarning.Store(systemUsesCable())
				}
			}
		}()
	}
	s.current.Store(session)
	if !webOnly {
		s.gate = initMatchGate()
	}
	if runtime.GOOS == "windows" && !webOnly && keyPath == "" {
		defer s.finishOnce.Do(s.finishVoice)
		defer quit()
	}
	if runtime.GOOS == "windows" && !webOnly && keyPath == "" && !s.recoverVoice() && session.lib.Options.Output != "" && !usesBoundMic(session.lib.Options) {
		if result, e := s.changeDota(false, true); e == nil && result != "" {
			s.note(result)
		}
	}
	if session.lib.Options.Virtual && runtime.GOOS == "linux" && !webOnly {
		device, cleanup, err := audio.Virtual()
		if err != nil {
			s.note("PipeWire · " + err.Error())
		} else {
			s.virtual = device
			defer cleanup()
		}
	}
	s.logbook.start = time.Now()
	go s.logbook.run(ctx)
	server := http.Server{Handler: s, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 90 * time.Second, IdleTimeout: 25 * time.Second}
	go func() {
		if err := server.Serve(ln); err != nil && err != http.ErrServerClosed {
			quit()
		}
	}()
	defer func() {
		end, c := context.WithTimeout(context.Background(), 3*time.Second)
		defer c()
		quit()
		s.finishOnce.Do(s.finishVoice)
		server.Shutdown(end)
		s.stopTest()
		s.testWG.Wait()
	}()
	if webOnly {
		fmt.Println(s.url)
		<-ctx.Done()
		return nil
	}
	defer linuxTray(s)()
	if e := s.startGameSession(play, join); e != nil {
		return e
	}
	if !background && !play && !earlyPanel {
		go func() {
			if er := openPanel(s.url); er != nil {
				fatalNotice("Не удалось открыть окно MorphWheels · " + er.Error())
			}
		}()
	}
	for ctx.Err() == nil {
		a := &app{live: live{st: s}, overlay: true, done: make(chan result, 16), dial: map[wheel.Key]*render.Dial{}}
		a.syncLibrary()
		err := native(ctx, a)
		a.abort()
		a.wg.Wait()
		s.ready.Store(false)
		if s.gate == nil {
			s.game.Store(false)
		}
		if err == nil {
			break
		}
		s.issue.Store(err.Error())
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
	return nil
}

func isStudioOnline() bool {
	c, e := net.DialTimeout("tcp4", "127.0.0.1:47381", time.Second)
	if e == nil {
		c.Close()
		return true
	}
	return false
}
