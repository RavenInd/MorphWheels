package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/gen2brain/wasapi"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var quadHash string // SHA-256 of the bundled helper, supplied by the release build
var errOtherMicOwner = errors.New("Микрофон настроен для другого пользователя Windows")

const micConfig = `SOFTWARE\MorphWheelsMic21`
const micOwner = "{B13D2B68-3421-477A-B66E-6E5D2D2902F9}"

func init() {
	startQuad = launchQuad
	restartDefaults = func(id string) bool {
		for _, role := range []wasapi.Role{wasapi.Console, wasapi.Multimedia, wasapi.Communications} {
			d, e := wasapi.DefaultDevice(wasapi.Capture, role)
			if e != nil || !strings.EqualFold(d.ID, id) {
				return false
			}
		}
		return true
	}
	checkEffect = checkInstalledEffect
	configuredMic = func() string { _, name, _, _ := installedMic(); return name }
}

// Persistent registration is distinct from a pending Mic Check rollback.
// This code reads the installer-owned values only.
func installedMic() (id, name string, present bool, err error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, micConfig, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		// A crash between removal of A and registration of B can leave only the recovery record.
		k, err = registry.OpenKey(registry.LOCAL_MACHINE, micConfig+"Rollback", registry.QUERY_VALUE|registry.WOW64_64KEY)
		if errors.Is(err, registry.ErrNotExist) {
			return "", "", false, nil
		}
	}
	if err != nil {
		return "", "", false, err
	}
	defer k.Close()
	owner, _, _ := k.GetStringValue("Owner")
	sid, _, _ := k.GetStringValue("Account")
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", "", false, err
	}
	if owner != micOwner {
		return "", "", false, errors.New("Установка микрофона не опознана")
	}
	account, e := windows.StringToSid(sid)
	if e != nil || account.String() != sid {
		return "", "", false, errors.New("Не распознан владелец профиля микрофона")
	}
	if sid != user.User.Sid.String() {
		return "", "", false, errOtherMicOwner
	}
	guid, _, _ := k.GetStringValue("Endpoint")
	id = "{0.0.1.00000000}." + guid
	installed, _, _ := k.GetIntegerValue("Installed")
	if installed != 1 || !micEndpoint.MatchString(id) {
		return "", "", true, errors.New("Установка эффекта не завершена. Открой «Настройка микрофона MorphWheels» в меню «Пуск»")
	}
	name, _, _ = k.GetStringValue("Label")
	if name == "" {
		name = "Микрофон Windows"
	}
	return id, name, true, nil
}

type quadShell struct {
	size, mask                    uint32
	hwnd                          uintptr
	verb, file, args, cwd         *uint16
	show                          int32
	inst, idList, class, classKey uintptr
	hot                           uint32
	icon                          uintptr
	process                       windows.Handle
}

var shellExQuad = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
var openQuadMap = windows.NewLazySystemDLL("kernel32.dll").NewProc("OpenFileMappingW")

// Keep both the helper and its immediate directory open until the OS
// accepts the launch (including the UAC prompt). Hash the same open handle.
// This complements the embedded pin, it does not authenticate the parent.
type micLaunch struct {
	file *os.File
	dir  windows.Handle
}

func (g micLaunch) close() {
	if g.file != nil {
		_ = g.file.Close()
	}
	if g.dir != 0 && g.dir != windows.InvalidHandle {
		_ = windows.CloseHandle(g.dir)
	}
}
func lockMicProgram(path, pin string) (micLaunch, error) {
	var guard micLaunch
	fail := func() (micLaunch, error) {
		guard.close()
		return micLaunch{}, errors.New("Проверка MorphSession.exe не пройдена. Переустанови MorphWheels")
	}
	if !filepath.IsAbs(path) || len(pin) != 64 {
		return fail()
	}
	dir, e := windows.CreateFile(wide(filepath.Dir(path)), windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return fail()
	}
	guard.dir = dir
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(dir, &info) != nil ||
		info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != windows.FILE_ATTRIBUTE_DIRECTORY {
		return fail()
	}
	h, e := windows.CreateFile(wide(path), windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return fail()
	}
	guard.file = os.NewFile(uintptr(h), path)
	if windows.GetFileInformationByHandle(h, &info) != nil || info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		return fail()
	}
	st, e := os.Lstat(path)
	if e != nil {
		return fail()
	}
	hash, e := hashOpenAsset(guard.file, st)
	if e != nil || hex.EncodeToString(hash[:]) != pin {
		return fail()
	}
	return guard, nil
}

func micProgram() (micLaunch, error) {
	path, err := voiceTool("MorphSession.exe")
	if err != nil {
		return micLaunch{}, errors.New("Переустанови MorphWheels. Модуль MorphSession.exe не найден")
	}
	return lockMicProgram(path, quadHash)
}

// Start the audio player as a normal child process. No shell verb or
// implicit elevation, even on errors. Arguments cannot choose a setup mode.
func quadProcess(ctx context.Context, nonce string) (windows.Handle, error) {
	guard, err := micProgram()
	if err != nil {
		return 0, err
	}
	defer guard.close()
	path := guard.file.Name()
	cmd := exec.CommandContext(ctx, path, "start", strconv.Itoa(os.Getpid()), nonce)
	cmd.Dir = filepath.Dir(path)
	if err = cmd.Start(); err != nil {
		return 0, err
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid))
	go func() { _ = cmd.Wait() }()
	return h, err
}

// Inspect the same endpoint, registry and binary as playback, without
// opening the microphone. A failed inspection never implies setup consent.
func inspectMicProfile() error {
	guard, err := micProgram()
	if err != nil {
		return err
	}
	defer guard.close()
	path := guard.file.Name()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "inspect", strconv.Itoa(os.Getpid()))
	cmd.Dir = filepath.Dir(path)
	if err = cmd.Run(); err == nil {
		return nil
	}
	if e, ok := err.(*exec.ExitError); ok {
		if problem := profileIssue(e.ExitCode()); problem != nil {
			return problem
		}
	}
	return errors.New("Не удалось проверить профиль микрофона. Повтори проверку через меню «Пуск»")
}

// This optional check never handles PCM in Go and cannot change the binding.
func checkInstalledEffect(ctx context.Context) error {
	guard, err := micProgram()
	if err != nil {
		return err
	}
	defer guard.close()
	path := guard.file.Name()
	cmd := exec.CommandContext(ctx, path, "check", strconv.Itoa(os.Getpid()))
	cmd.Dir = filepath.Dir(path)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return errors.New("Проверка микрофона прервана")
		}
		if e, ok := err.(*exec.ExitError); ok {
			if problem := profileIssue(e.ExitCode()); problem != nil {
				return problem
			}
			if e.ExitCode() == 21 {
				return errors.New("Эффект не ответил. Закрой другие приложения записи и проверь улучшения звука Windows")
			}
		}
		return errors.New("Не удалось проверить установленный микрофон. Проверь подключение и настройку эффекта")
	}
	return nil
}

// Called exclusively by installation(), including explicit maintenance.
// There is no elevated server and no command IPC on this path.
func adminMicProcess(action string) (windows.Handle, error) {
	if action != "install" && action != "remove" {
		return 0, errors.New("Недопустимое действие установки")
	}
	guard, err := micProgram()
	if err != nil {
		return 0, err
	}
	defer guard.close()
	path := guard.file.Name()
	arg := fmt.Sprintf("%s %d", action, os.Getpid())
	info := quadShell{mask: 0x40 | 0x100 | 0x400, verb: wide("runas"), file: wide(path), args: wide(arg), cwd: wide(filepath.Dir(path)), show: 1}
	info.size = uint32(unsafe.Sizeof(info))
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); hr == nil || hr == windows.Errno(1) {
		defer windows.CoUninitialize()
	}
	ret, _, e := shellExQuad.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(&info)
	if ret == 0 || info.process == 0 {
		return 0, fmt.Errorf("Настройка микрофона отменена или недоступна · %v", e)
	}
	return info.process, nil
}
func setupMicEffect(action string) error {
	proc, err := adminMicProcess(action)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(proc)
	if state, e := windows.WaitForSingleObject(proc, windows.INFINITE); e != nil || state != windows.WAIT_OBJECT_0 {
		return errors.New("Не удалось дождаться настройки микрофона")
	}
	var code uint32
	if e := windows.GetExitCodeProcess(proc, &code); e != nil {
		return e
	}
	if code == 2 {
		return errors.New("Настройка микрофона отменена")
	}
	if code != 0 {
		return errors.New("Настройка микрофона не завершена")
	}
	return nil
}
func quadMap(nonce string) (*quadBox, func()) {
	const rights = windows.FILE_MAP_READ | windows.FILE_MAP_WRITE
	name := wide(`Local\MorphWheels.Quad.` + nonce)
	v, _, _ := openQuadMap.Call(rights, 0, uintptr(unsafe.Pointer(name)))
	runtime.KeepAlive(name)
	if v == 0 {
		return nil, nil
	}
	defer windows.CloseHandle(windows.Handle(v))
	ptr, e := windows.MapViewOfFile(windows.Handle(v), rights, 0, 0, unsafe.Sizeof(quadBox{}))
	if e != nil || ptr == 0 {
		return nil, nil
	}
	// MapViewOfFile returns a native LPVOID represented by x/sys as a machine
	// word. Read it as a pointer to the pointer-free IPC layout. Windows owns
	// this view until UnmapViewOfFile, guarded by quadRun.mu.
	release := func() { windows.UnmapViewOfFile(ptr) }
	if ptr%unsafe.Alignof(quadBox{}) != 0 || unsafe.Sizeof(quadBox{}) != 960060 {
		release()
		return nil, nil
	}
	box := *(**quadBox)(unsafe.Pointer(&ptr))
	if box.Magic.Load() != quadMagic {
		release()
		return nil, nil
	}
	return box, release
}
func launchQuad(s *Studio, q *quadRun, action string) error {
	var token [16]byte
	if _, e := rand.Read(token[:]); e != nil {
		return e
	}
	nonce := hex.EncodeToString(token[:])
	if action != "start" {
		return errors.New("Выбери настройку через меню «Пуск»")
	}
	target, _, present, err := installedMic()
	if err != nil {
		return err
	}
	if !present {
		return errors.New("Чтобы установить эффект, открой «Настройка микрофона MorphWheels» в меню «Пуск»")
	}
	// Subscribe before the first lookup so a fast replug during startup is
	// visible too. The periodic check also covers dropped events.
	var events <-chan wasapi.DeviceEvent
	if watcher, e := wasapi.WatchDevices(); e == nil {
		defer watcher.Close()
		events = watcher.C
	}
	retry := func() bool {
		active := s.current.Load()
		id, _, _, e := installedMic()
		return e == nil && strings.EqualFold(id, target) && !s.leaving() && active != nil && wantsMic(active.lib.Options)
	}
	d, err := q.waitInput(s.ctx, target, endpointChoice, 400*time.Millisecond, retry)
	if q.stopping.Load() || s.ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return err
	}
	q.input.Store(&d)
	// Keep endpoint enumeration off both the game event loop and the
	// helper heartbeat. The watcher owns no handles to the IPC mapping.
	watchCtx, stopWatch := context.WithCancel(s.ctx)
	defer stopWatch()
	watch := micRecovery{run: q, target: target, formatReady: captureFormatReady}
	watch.observe(time.Now(), true)
	go watch.monitor(watchCtx, events)
	// A device which was missing at launch can still be initializing the
	// installed effect. Do not start the helper against a half-ready input.
	for q.micState.Load() != 0 && !q.stopping.Load() {
		select {
		case <-s.ctx.Done():
			return nil
		case <-time.After(100 * time.Millisecond):
		}
	}
	if q.stopping.Load() || s.ctx.Err() != nil {
		return nil
	}
	// Setup may have changed the binding while the device was missing.
	if id, _, _, e := installedMic(); e != nil || !strings.EqualFold(id, target) {
		return errors.New("Проверь подключение микрофона в разделе «Звук»")
	}
	child, cancel := context.WithCancel(context.Background())
	defer cancel()
	proc, err := quadProcess(child, nonce)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(proc)
	var box *quadBox
	var unmap func()
	defer func() {
		q.stopping.Store(true)
		q.mu.Lock()
		q.box = nil
		if unmap != nil {
			unmap()
		}
		q.mu.Unlock()
	}()
	started := false
	var lastStatus uint32
	deadline := time.Now().Add(5 * time.Second)
	var stopDeadline time.Time
	for {
		rc, err := windows.WaitForSingleObject(proc, 65)
		if err != nil {
			return err
		}
		if rc == windows.WAIT_OBJECT_0 {
			if box != nil && box.State.Load() == quadClosed {
				return nil
			}
			var code uint32
			if windows.GetExitCodeProcess(proc, &code) == nil {
				if problem := profileIssue(int(code)); problem != nil {
					return problem
				}
			}
			return errors.New("Не удалось подключить микрофон. Проверь вход и его эффекты в Windows")
		}
		if s.ctx.Err() != nil || q.stopping.Load() {
			if box == nil {
				return nil
			}
			if stopDeadline.IsZero() {
				stopDeadline = time.Now().Add(2 * time.Second)
			}
			if time.Now().After(stopDeadline) {
				return errors.New("Помощник микрофона не ответил на остановку")
			}
		} else if !started && time.Now().After(deadline) {
			return errors.New("Модуль микрофона не ответил вовремя")
		}
		if box == nil {
			box, unmap = quadMap(nonce)
			if box == nil {
				continue
			}
			q.mu.Lock()
			q.box = box
			q.mu.Unlock()
		}
		if s.ctx.Err() != nil || q.stopping.Load() {
			box.Stop.Store(1)
			q.phase.Store(quadClosing)
		} else {
			box.Pulse.Add(1)
			state := box.State.Load()
			if state == quadReady {
				started = true
			}
			q.phase.Store(state)
			q.syncDiscord(box)
			if status := q.status(); status != lastStatus {
				lastStatus = status
				if status == quadReady {
					s.note("Подключён вход · " + s.sessionInput())
				}
			}
		}
	}
}

// Restrict the check to active capture endpoints. No capture stream,
// game process probe, default-device fallback or effects setup here.
func captureState(target string) (bool, error) {
	devices, err := wasapi.Devices(wasapi.Capture, wasapi.StateActive)
	if err == nil {
		for _, d := range devices {
			if d.State == wasapi.StateActive && strings.EqualFold(d.ID, target) {
				return true, nil
			}
		}
	}
	return false, err
}

// Query IAudioClient::GetMixFormat on the selected endpoint. This never
// initializes or starts capture and cannot compete with Dota for a stream.
func captureFormatReady(target string) bool {
	if target == "" {
		return false
	}
	cfg, err := wasapi.MixFormat(target, wasapi.Capture)
	return err == nil && cfg.Rate > 0 && cfg.Channels > 0
}

func (m *micRecovery) monitor(ctx context.Context, events <-chan wasapi.DeviceEvent) {
	tick := time.NewTimer(0)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-events:
			if !ok {
				events = nil
			} else {
				if e.Kind == wasapi.DefaultDeviceChanged || !m.changed(e.ID) {
					continue
				}
				// Let the endpoint list catch up to a removal notification.
				tick.Reset(150 * time.Millisecond)
				continue
			}
		case <-tick.C:
		}
		present, _ := captureState(m.target)
		m.observe(time.Now(), present)
		delay := 5 * time.Second
		if events == nil || m.run.micState.Load() != 0 {
			delay = 500 * time.Millisecond
		}
		tick.Reset(delay)
	}
}
