package main

import (
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
	"strings"
	"time"
	"unsafe"
)

func wide(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }
func openSteam(url string) error {
	return windows.ShellExecute(0, wide("open"), wide(url), nil, nil, 1)
}
func fatalNotice(s string) { windows.MessageBox(0, wide(s), wide("MorphWheels"), 16) }
func applyStartup(enable bool) (func() error, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	undo, err := changeWatch(exe, enable, readWatcher, writeWatcher)
	if err != nil {
		return nil, err
	}
	if enable {
		if e := launchWorker(exe, "-watch-dota"); e != nil {
			if undo != nil {
				e = errors.Join(e, undo())
			}
			return nil, e
		}
	} else if undo != nil {
		return func() error {
			if err := undo(); err != nil {
				return err
			}
			return launchWorker(exe, "-watch-dota")
		}, nil
	}
	return undo, nil
}

func writeWatcher(next watchValue) error {
	if next.present {
		if next.path == "" {
			return errWatchConflict
		}
		k, _, err := registry.CreateKey(registry.CURRENT_USER, runPath, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
		return k.SetStringValue("GachiDuo", watchCommand(next.path))
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, runPath, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err = k.DeleteValue("GachiDuo"); errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

func removeWatcher(exe string) error {
	_, err := changeWatch(exe, false, readWatcher, writeWatcher)
	return err
}

// A retry may run after the user or another installation changed Run.
func restoreWatcher(exe string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	_, _, err = k.GetStringValue("GachiDuo")
	if errors.Is(err, registry.ErrNotExist) {
		return k.SetStringValue("GachiDuo", watchCommand(exe))
	}
	return err
}
func gameRunning() bool { pid, _ := dotaProcess(); return pid != 0 }

type notifyIcon struct {
	Size           uint32
	Window         uintptr
	ID, Flags, Msg uint32
	Icon           uintptr
	Tip            [128]uint16
	State, Mask    uint32
	Info           [256]uint16
	Version        uint32
	Title          [64]uint16
	InfoFlags      uint32
	GUID           [16]byte
	BalloonIcon    uintptr
}

var notify = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")

func tray(h uintptr, op uintptr) bool {
	inst, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	n := notifyIcon{Window: h, ID: 1, Flags: 7, Msg: 0x8051, Icon: user("LoadImageW", inst, 101, 1, user("GetSystemMetrics", 49), user("GetSystemMetrics", 50), 0x8000)}
	n.Size = uint32(unsafe.Sizeof(n))
	t, _ := windows.UTF16FromString("MorphWheels · Dota 2")
	copy(n.Tip[:], t)
	v, _, _ := notify.Call(op, uintptr(unsafe.Pointer(&n)))
	return v != 0
}
func menu(h uintptr, s *Studio) {
	m := user("CreatePopupMenu")
	if m == 0 {
		return
	}
	defer user("DestroyMenu", m)
	label := "Пауза"
	if s.paused.Load() {
		label = "Возобновить"
	}
	items := []string{"Открыть MorphWheels", label, "Остановить звук", "Выйти"}
	if s.pendingVoice() && !dotaClosed() {
		items[3] = "Выйти после Dota 2"
	}
	if s.waiting() {
		items[3] = "Отменить выход после Dota 2"
		items = append(items, "Выйти сейчас…")
	}
	for i, name := range items {
		if s.english() {
			name = englishStatus(name)
		}
		user("AppendMenuW", m, 0, uintptr(i+1), uintptr(unsafe.Pointer(wide(name))))
	}
	var pos point
	user("GetCursorPos", uintptr(unsafe.Pointer(&pos)))
	user("SetForegroundWindow", h)
	id := user("TrackPopupMenu", m, 0x102, uintptr(pos.X), uintptr(pos.Y), 0, h, 0)
	user("PostMessageW", h, 0, 0, 0)
	switch id {
	case 1:
		go openPanel(s.url)
	case 2:
		s.pause(!s.paused.Load())
	case 3:
		s.stopAll()
	case 4:
		if !s.resumeSession() {
			if _, e := s.requestExit(false); e != nil {
				fatalNotice(e.Error())
			}
		}
	case 5:
		msg := "Выйти сейчас? Для восстановления микрофона закрой Dota 2 и запусти MorphWheels ещё раз."
		if s.english() {
			msg = "Quit now? Close Dota 2 and reopen MorphWheels to restore the microphone."
		}
		if askDialog(msg) {
			s.requestExit(true)
		}
	}
}

var vkNames = func() map[uintptr]string {
	m := map[uintptr]string{5: "MOUSE4", 6: "MOUSE5", 8: "BACKSPACE", 9: "TAB", 13: "ENTER", 32: "SPACE", 33: "PGUP", 34: "PGDN", 35: "END", 36: "HOME", 37: "LEFT", 38: "UP", 39: "RIGHT", 40: "DOWN", 45: "INSERT", 46: "DEL"}
	for i := uintptr(0); i < 24; i++ {
		m[112+i] = fmt.Sprintf("F%d", i+1)
	}
	for i := uintptr(0); i < 10; i++ {
		m[96+i] = fmt.Sprintf("NUM%d", i)
	}
	for _, ch := range "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789" {
		m[uintptr(ch)] = string(ch)
	}
	return m
}()

func baseVK(key string) uintptr {
	names := strings.Split(key, "+")
	base := names[len(names)-1]
	for n, v := range vkNames {
		if v == base {
			return n
		}
	}
	return 0
}
func pressed(v uintptr) bool { return user("GetAsyncKeyState", v)&0x8000 != 0 }
func shortcut(v uintptr) string {
	key := vkNames[v]
	if key == "" || pressed(91) || pressed(92) {
		return ""
	}
	if pressed(16) {
		key = "SHIFT+" + key
	}
	if pressed(18) {
		key = "ALT+" + key
	}
	if pressed(17) {
		key = "CTRL+" + key
	}
	return key
}

// x64 INPUT union, using either KEYBDINPUT or MOUSEINPUT.
type inputEvent struct {
	Kind uint32
	Pad  uint32
	Body [8]uint32
}

func button(v uintptr, down bool) inputEvent {
	var ev inputEvent
	if v == 5 || v == 6 {
		ev.Body[2] = uint32(v - 4)
		ev.Body[3] = 0x80
		if !down {
			ev.Body[3] = 0x100
		}
	} else {
		ev.Kind = 1
		ev.Body[0] = uint32(v) | uint32(user("MapVirtualKeyW", v, 0)&255)<<16
		if !down {
			ev.Body[1] = 2
		}
		if v >= 33 && v <= 46 {
			ev.Body[1] |= 1
		}
	}
	return ev
}
func sendKeys(keys ...inputEvent) error {
	if len(keys) == 0 {
		return nil
	}
	n := user("SendInput", uintptr(len(keys)), uintptr(unsafe.Pointer(&keys[0])), unsafe.Sizeof(keys[0]))
	if n != uintptr(len(keys)) {
		// Release only keys from a partial chord.
		for i := int(n) - 1; i >= 0; i-- {
			ev := keys[i]
			if ev.Kind == 1 && ev.Body[1]&2 == 0 {
				ev.Body[1] |= 2
				user("SendInput", 1, uintptr(unsafe.Pointer(&ev)), unsafe.Sizeof(ev))
			}
		}
		return fmt.Errorf("Windows отклонила ввод")
	}
	return nil
}
func modifiersFree() bool {
	return !pressed(16) && !pressed(17) && !pressed(18) && !pressed(91) && !pressed(92)
}
func startVoice(key string, eligible func() bool) (func() error, error) {
	v := baseVK(key)
	if v == 0 || strings.Contains(key, "+") || !modifiersFree() || pressed(v) || !eligible() {
		return nil, errors.New("клавиша занята, не определена или потерян фокус")
	}
	if e := sendKeys(button(v, true)); e != nil {
		return nil, e
	}
	return func() error {
		var err error
		for i := 0; i < 3; i++ {
			if err = sendKeys(button(v, false)); err == nil {
				return nil
			}
			if i < 2 {
				time.Sleep(5 * time.Millisecond)
			}
		}
		return err
	}, nil
}
func deliverChat(h uintptr, label, bind string, auto bool, eligible func() bool) error {
	if !auto {
		return writePhrase(h, label, eligible)
	}
	v := baseVK(bind)
	if v == 0 || !eligible() || !modifiersFree() || pressed(v) || pressed(13) || pressed('V') || strings.HasPrefix(strings.TrimSpace(label), "/") {
		return errors.New("ввод отменён, проверь клавиши, текст и фокус")
	}
	if err := writePhrase(h, label, eligible); err != nil {
		return err
	}
	seq := user("GetClipboardSequenceNumber")
	ok := func() bool {
		return user("GetClipboardOwner") == h && seq != 0 && seq == user("GetClipboardSequenceNumber") && eligible() && modifiersFree() && !pressed(27) && !pressed(13)
	}
	if !ok() {
		return errors.New("изменился фокус или буфер")
	}
	keys := []inputEvent{button(v, true), button(v, false)}
	if strings.HasPrefix(bind, "SHIFT+") {
		keys = append([]inputEvent{button(16, true)}, keys...)
		keys = append(keys, button(16, false))
	}
	if e := sendKeys(keys...); e != nil {
		return e
	}
	time.Sleep(110 * time.Millisecond)
	if !ok() {
		return errors.New("вставка отменена")
	}
	if e := sendKeys(button(17, true), button('V', true), button('V', false), button(17, false)); e != nil {
		return e
	}
	time.Sleep(90 * time.Millisecond)
	if !ok() {
		return errors.New("отправка отменена")
	}
	return sendKeys(button(13, true), button(13, false))
}
func linuxTray(s *Studio) func() { return func() {} }
func nativeClient() bool         { return false }
func runPanel() error            { return nil }
