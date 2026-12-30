package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// Secondary launcher: let the long-lived studio supervise the editor, even
// when opened from a desktop shortcut while the studio is already in the tray.
const openEditorMessage = 0x8052

func reopenPanel(_ string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	editor := filepath.Join(filepath.Dir(exe), "MorphWheelsClient.exe")
	for i := 0; i < 50; i++ {
		if focusEditor(editor) || visitInstalledWindow(overlayClass, exe, func(h windows.HWND) bool {
			return user("PostMessageW", uintptr(h), openEditorMessage, 0, 0) != 0
		}) {
			return nil
		}
		time.Sleep(80 * time.Millisecond)
	}
	return errors.New("Не удалось найти окно MorphWheels. Повтори запуск.")
}

func focusEditor(exe string) bool {
	return visitInstalledWindow(editorClass, exe, func(hwnd windows.HWND) bool {
		h := uintptr(hwnd)
		if user("IsIconic", h) != 0 {
			user("ShowWindowAsync", h, 9)
		}
		user("SetForegroundWindow", h)
		return true
	})
}

func openPanel(url string) error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	exe := filepath.Join(filepath.Dir(path), "MorphWheelsClient.exe")
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	current := func() bool {
		b, err := os.ReadFile(filepath.Join(dir, "GachiDuo", "active"))
		return err == nil && string(b) == url && !launchBlocked()
	}
	// Acquire before starting the child, including in the short gap between
	// an early startup failure and a single retry with a clean WebView profile.
	for i := 0; i < 25; i++ {
		lock, err := windows.CreateMutex(nil, false, wide(`Local\MorphWheels.Client.0191`))
		if err == windows.ERROR_ALREADY_EXISTS {
			if lock != 0 {
				windows.CloseHandle(lock)
			}
			if focusEditor(exe) {
				return nil
			}
			time.Sleep(80 * time.Millisecond)
			continue
		}
		if err != nil {
			return err
		}
		if !current() {
			windows.CloseHandle(lock)
			return nil
		}
		if base, e := os.UserCacheDir(); e == nil {
			directory := filepath.Join(base, "MorphWheels")
			_ = os.MkdirAll(directory, 0700)
			_ = os.WriteFile(filepath.Join(directory, "client.log"), []byte("MorphWheels 0.22.0 D22\n"+time.Now().Format("15:04:05.000")+" launch -view\n"), 0600)
		}
		cmd := exec.Command(exe, "-view")
		if err = cmd.Start(); err != nil {
			windows.CloseHandle(lock)
			return err
		}
		go func() {
			defer windows.CloseHandle(lock)
			failure := cmd.Wait()
			if failure == nil || !current() {
				return
			}
			var status *exec.ExitError
			if errors.As(failure, &status) && status.ExitCode() == 16 {
				fatalNotice("Для окна нужен Microsoft Edge WebView2 Runtime. Повтори установку MorphWheels или восстанови WebView2 Evergreen.")
				return
			}
			if e := exec.Command(exe, "-fresh-view").Run(); e != nil && current() {
				fatalNotice("Не удалось отобразить интерфейс. Проверь Microsoft Edge WebView2 Runtime и повторно открой MorphWheels. Диагностика сохранена в %LOCALAPPDATA%\\MorphWheels\\client.log")
			}
		}()
		return nil
	}
	return nil
}
