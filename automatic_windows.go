package main

import (
	"bytes"
	"errors"
	"example.com/gachiduo/internal/dotakeys"
	"fmt"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func hasRuntime() bool {
	v, e := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
	return e == nil && v != "" && v != "0.0.0.0"
}
func installRuntime() error {
	if hasRuntime() {
		return nil
	}
	c := http.Client{Timeout: 45 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || r.URL.Scheme != "https" || !strings.HasSuffix(strings.ToLower(r.URL.Hostname()), ".microsoft.com") {
			return errors.New("Неожиданный адрес загрузки")
		}
		return nil
	}}
	res, e := c.Get("https://go.microsoft.com/fwlink/p/?LinkId=2124703")
	if e != nil {
		return e
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if e != nil || res.StatusCode != 200 || len(b) >= 8<<20 || !bytes.HasPrefix(b, []byte("MZ")) {
		return errors.New("Не удалось загрузить установщик WebView2")
	}
	dir, e := os.MkdirTemp(os.Getenv("LOCALAPPDATA"), "MorphWheels-WebView2-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "MicrosoftEdgeWebview2Setup.exe")
	if e := os.WriteFile(path, b, 0600); e != nil {
		return e
	}
	h, e := windows.CreateFile(wide(path), windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return e
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	actual, e := io.ReadAll(io.LimitReader(f, int64(len(b))+1))
	if e != nil || !bytes.Equal(b, actual) {
		return errors.New("Изменён файл установки WebView2")
	}
	if e := verifyInstaller(path); e != nil {
		return e
	}
	if e := exec.Command(path, "/silent", "/install").Run(); e != nil {
		return e
	}
	if !hasRuntime() {
		return errors.New("Установи WebView2 Evergreen и повтори установку")
	}
	return nil
}

type steamUser struct{ file, id, exe string }

func steamTarget() (steamUser, error) {
	pid, known := processNamed("steam.exe")
	id := dotakeys.ActiveSteamUser()
	if !known || pid != 0 && id == "" {
		return steamUser{}, errors.New("Войди в нужный профиль Steam")
	}
	var found steamUser
	for _, root := range dotakeys.SteamRoots() {
		entries, _ := os.ReadDir(filepath.Join(root, "userdata"))
		for _, entry := range entries {
			key := entry.Name()
			n, e := strconv.ParseUint(key, 10, 32)
			if e != nil || n == 0 || key != strconv.FormatUint(n, 10) || !entry.IsDir() || id != "" && id != key {
				continue
			}
			base := filepath.Join(root, "userdata", key)
			ok := true
			for _, sub := range []string{"config", "570"} {
				st, err := os.Lstat(filepath.Join(base, sub))
				if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
					ok = false
				}
			}
			if !ok {
				continue
			}
			file := filepath.Join(base, "config", "localconfig.vdf")
			if st, e := os.Lstat(file); e != nil || !st.Mode().IsRegular() {
				continue
			}
			if found.file != "" && !strings.EqualFold(file, found.file) {
				return steamUser{}, errors.New("Несколько профилей. Открой Steam в нужном аккаунте")
			}
			found = steamUser{file, key, filepath.Join(root, "steam.exe")}
		}
	}
	if found.file == "" {
		return found, errors.New("Не найден профиль Dota 2. Запусти игру один раз и закрой её")
	}
	return found, nil
}
func steamClosed() bool {
	pid, known := processNamed("steam.exe")
	return known && pid == 0 && dotaClosed()
}

func configureSteam(dir string, mode steamLaunchMode, bridge ...bool) error {
	if !dotaClosed() {
		return errors.New("Сначала закрой Dota 2")
	}
	t, e := steamTarget()
	if e != nil {
		return e
	}
	record := steamRecord(dir, t.id)
	b, e := readSteam(t.file)
	if e != nil {
		return e
	}
	var cfgErr error
	owned := false
	if _, err := os.Lstat(backupFile(dir, t.id) + ".ready"); err == nil {
		if p, ok := activeVoiceStage(filepath.Join(dir, "library.json"), t.id); ok {
			if mode == steamDetach {
				_ = p.clear()
			} else if r, e := p.snapshot(); e == nil && p.ready(r) {
				owned = true
			}
		}
	}
	if mode == steamBefore && !owned {
		if cfg, err := voiceCFGPath(t.id); err != nil {
			cfgErr = err
		} else if _, err := os.Lstat(cfg); !os.IsNotExist(err) {
			if stored, e := loadVoiceBackup(backupFile(dir, t.id)); e == nil && stored.Temporary {
				cleanupTemporary(t.id, stored)
			}
			if _, e := os.Lstat(cfg); !os.IsNotExist(e) {
				cfgErr = errors.New("Файл " + voiceFilename(t.id) + " уже существует. Проверь его перед включением микрофона")
			}
		}
		if cfgErr != nil {
			mode = steamBasic
		}
	}
	planned, err := planSteam(b, t.id, mode)
	if err != nil {
		return err
	}
	var changeBridge bool
	if len(bridge) > 0 {
		_, err := os.Lstat(record + ".mw31")
		changeBridge = bridge[0] || !os.IsNotExist(err)
	}
	if _, pendingErr := os.Lstat(record + ".pending"); !changeBridge && os.IsNotExist(pendingErr) && bytes.Equal(b, planned) {
		return cfgErr
	}
	action := "добавить " + gsiFlag
	if mode == steamBefore {
		action = "настроить прямой запуск и автоматический выбор микрофона"
	}
	if mode == steamDetach {
		action = "отключить автоматический выбор микрофона"
	}
	if changeBridge {
		action += " и настроить переподключение через Dota (Insert)"
	}
	return whileSteamClosed(t, action, t.id, func() error {
		if e := applySteamMode(t.file, record, t.id, mode, steamClosed); e != nil {
			return e
		}
		if changeBridge {
			link, e := resolveBridge(dotakeys.SteamRoots(), t.file, record, t.id)
			if e != nil {
				return e
			}
			if bridge[0] {
				local, _, e := dotakeys.ProfileConfig(t.id)
				if e != nil || !link.keysFree(local) {
					if err := link.configure(false, steamClosed); err != nil {
						return err
					}
					return insertConflict
				}
			}
			if e = link.configure(bridge[0], steamClosed); e != nil {
				return e
			}
		}
		return cfgErr
	})
}

// Removing the integration is independent of the active Steam user.
// Ask once for the batch and retain the per-profile journals on failure.
func uninstallSteam(dir string) error {
	ids, err := steamRemovalIDs(dir)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	return whileSteamClosed(steamUser{}, "вернуть параметры запуска", strings.Join(ids, ", "), func() error {
		return restoreSteamProfiles(dir, dotakeys.SteamRoots(), ids, steamClosed)
	})
}

var errSteamDeclined = errors.New("Изменение параметров Steam пропущено")

func whileSteamClosed(t steamUser, action, profiles string, apply func() error) error {
	removing := t.id == ""
	pid, ok := processNamed("steam.exe")
	if !ok {
		return errors.New("Не удалось проверить Steam")
	}
	if pid != 0 {
		if !askDialog("Перезапустить Steam, чтобы " + action + " для Dota 2? Профили Steam — " + profiles + ".\n\nСохрани работу и закрой другие игры. Steam завершится штатно и снова откроется. Если выберешь «Нет», параметры останутся прежними.") {
			return errSteamDeclined
		}
		if (!removing && dotakeys.ActiveSteamUser() != t.id) || !dotaClosed() {
			return errors.New("Состояние Steam изменилось")
		}
		h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if e != nil {
			return e
		}
		defer windows.CloseHandle(h)
		var name [32768]uint16
		size := uint32(len(name))
		if e = windows.QueryFullProcessImageName(h, 0, &name[0], &size); e != nil {
			return e
		}
		running := filepath.Clean(windows.UTF16ToString(name[:size]))
		if removing {
			for _, root := range dotakeys.SteamRoots() {
				if exe := filepath.Join(root, "steam.exe"); strings.EqualFold(running, exe) {
					t.exe = exe
					break
				}
			}
		}
		if !strings.EqualFold(running, t.exe) {
			return errors.New("Не удалось подтвердить путь к Steam")
		}
		if e := verifyInstaller(t.exe); e != nil {
			return e
		}
		if e := launchWorker(t.exe, "-shutdown"); e != nil {
			return e
		}
		limit := time.Now().Add(60 * time.Second)
		for !steamClosed() {
			if time.Now().After(limit) {
				return errors.New("Steam не завершился. Параметры запуска не изменены")
			}
			time.Sleep(400 * time.Millisecond)
		}
		defer func() {
			if p, known := processNamed("steam.exe"); known && p == 0 {
				if e := launchWorker(t.exe, "-silent"); e != nil {
					fatalNotice("Открой Steam вручную")
					return
				}
			}
			if !removing {
				for i := 0; i < 40 && dotakeys.ActiveSteamUser() == ""; i++ {
					time.Sleep(400 * time.Millisecond)
				}
			}
		}()
	}
	if !steamClosed() {
		return errors.New("Состояние Steam изменилось")
	}
	return apply()
}

func (s *Studio) repairSteam() (string, error) {
	if s.webOnly || s.keyPath != "" || !s.configuring.CompareAndSwap(false, true) {
		return "", errors.New("Настройка недоступна")
	}
	defer s.configuring.Store(false)
	if err := configureSteam(filepath.Dir(s.file), steamBasic); err != nil {
		return "", err
	}
	return steamLinkStatus(), nil
}

func installedStartup(dir, target string, enabled bool) error {
	file := filepath.Join(dir, "library.json")
	s, e := loadLibrary(file)
	if e != nil {
		return e
	}
	undo, e := changeWatch(target, enabled, readWatcher, writeWatcher)
	if e != nil {
		return e
	}
	if s.lib.Options.Autostart == enabled {
		return nil
	}
	s.lib.Options.Autostart = enabled
	// Setup migrates .bak independently. Do not replace it when only the
	// startup option changed, especially if it holds the last copy of a user pack.
	if e := persistLibrary(file, s.lib, false); e != nil {
		if undo != nil {
			e = errors.Join(e, undo())
		}
		return fmt.Errorf("Сохранение автозапуска · %w", e)
	}
	return nil
}
