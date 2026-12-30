package main

import (
	"errors"
	"example.com/gachiduo/internal/dotakeys"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func askDialog(text string) bool {
	answer, err := windows.MessageBox(0, wide(text), wide("MorphWheels · "+version), 0x24)
	return err == nil && answer == 6
}
func installation(remove bool, flags string) error {
	src, e := os.Executable()
	if e != nil {
		return e
	}
	local := os.Getenv("LOCALAPPDATA")
	base := os.Getenv("APPDATA")
	if !filepath.IsAbs(base) || !filepath.IsAbs(local) {
		return fmt.Errorf("Не найдена папка профиля Windows")
	}
	dest := filepath.Join(local, "MorphWheels", version)
	shortcut := filepath.Join(base, "Microsoft", "Windows", "Start Menu", "Programs", "MorphWheels.lnk")
	playShortcut := filepath.Join(filepath.Dir(shortcut), "Dota 2 + MorphWheels.lnk")
	micShortcut := filepath.Join(filepath.Dir(shortcut), "Настройка микрофона MorphWheels.lnk")
	if !remove && flags != "prepare" && isStudioOnline() {
		return fmt.Errorf("Заверши MorphWheels через значок в трее и повтори попытку")
	}
	if remove {
		if !strings.EqualFold(filepath.Dir(src), dest) {
			return fmt.Errorf("Запусти удаление из установленной папки")
		}
		release, err := beginClientShutdown()
		if err != nil {
			return err
		}
		defer release()
		path := filepath.Join(base, "GachiDuo", policyFile)
		if !dotaClosed() && (!policyPending(path) || isStudioOnline()) {
			return errors.New("Сначала закрой Dota 2, затем повтори удаление")
		}
		if err := awaitRemovalIdle(dest, false); err != nil {
			return err
		}
		if err := restoreBeforeRemoval(path, dotaProcess, recoverInputPolicy); err != nil {
			return err
		}
		// Serialize the final check and cleanup with any worker still alive
		// after its client exited. The recovery child uses this lock too.
		unlock, err := lockInputPolicy()
		if err != nil {
			return errors.New("Идёт возврат входа Dota. Дождись завершения и повтори удаление")
		}
		defer unlock()
		if policyPending(path) || isStudioOnline() {
			return errors.New("Настройка входа Dota ещё не завершена. Дождись возврата и закрой MorphWheels")
		}
	}
	if !dotaClosed() {
		return fmt.Errorf("Сначала закрой Dota 2, затем повтори попытку")
	}
	if !remove && flags == "microphone" {
		if !strings.EqualFold(filepath.Dir(src), dest) {
			return fmt.Errorf("Открой настройку из меню «Пуск»")
		}
		if err := setupMicEffect("install"); err != nil {
			return err
		}
		windows.MessageBox(0, wide("Микрофон настроен. Запусти MorphWheels без прав администратора."), wide("MorphWheels"), 0x40)
		return nil
	}
	links := []struct{ file, arg string }{{shortcut, ""}, {playShortcut, "-play-dota"}, {micShortcut, "-wizard=microphone"}}
	if remove {
		config := filepath.Join(base, "GachiDuo")
		if _, id, err := dotakeys.LocalConfig(); err == nil {
			if _, err := loadVoiceBackup(backupFile(config, id)); err == nil {
				if !askDialog("В этом профиле Dota может быть изменён вход игры. Чтобы вернуть прежний микрофон, выбери «Нет» и в MorphWheels открой «Звук → Восстановление». Удалить приложение, оставив настройку игры и её резервную копию?") {
					return fmt.Errorf("Удаление отменено")
				}
			}
		}
		// Do not remove the app or uninstaller on failed system cleanup.
		_, _, ours, checkErr := installedMic()
		if ours {
			if err := setupMicEffect("remove"); err != nil {
				return err
			}
		} else if checkErr != nil && !errors.Is(checkErr, errOtherMicOwner) {
			return checkErr
		}
		if err := configureSteam(config, steamUninstall); err != nil {
			fatalNotice("Не все параметры Steam удалось вернуть. " + err.Error())
		}
		if err := setStartup(false); err != nil {
			return err
		}
		for _, v := range links {
			if err := manageShortcut(v.file, src, v.arg, true); err != nil {
				return err
			}
		}
		if err := desktopShortcut(src, false, true); err != nil {
			return err
		}
		if _, err := setupGSI(dotakeys.SteamRoots(), true); err != nil {
			fatalNotice("Проверь файл " + gsiFile + " · " + err.Error())
		}
		if err := awaitRemovalIdle(dest, true); err != nil {
			return err
		}
		if dotaClosed() {
			clearStages(filepath.Join(config, "library.json"), "")
		}
		// Keep user packs and recovery records for a later reinstall.
		os.Remove(filepath.Join(config, "active"))
		os.Remove(filepath.Join(config, cablePending))
		return nil
	}
	prepare := flags == "prepare"
	if prepare {
		flags = "00"
	}
	withDesktop, withMic, forceMic, choices, err := wizardOptions(flags)
	if err != nil {
		return err
	}
	config := filepath.Join(base, "GachiDuo")
	// Validate upgrades before any changes. On a fresh install installedStartup
	// will create the default library, so avoid decoding all clips twice.
	file := filepath.Join(config, "library.json")
	var prior *session
	if _, err = os.Stat(file); err == nil {
		prior, err = loadLibrary(file)
	} else if os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		return fmt.Errorf("Не удалось прочитать существующие паки. Данные сохранены без изменений. %w", err)
	}
	if err := verifyAudioBundle(filepath.Dir(src)); err != nil {
		return err
	}
	if err := installRuntime(); err != nil {
		return fmt.Errorf("Не удалось подготовить Microsoft WebView2. Проверь подключение к интернету или установи WebView2 Evergreen. %w", err)
	}
	if !dotaClosed() {
		return errors.New("Закрой Dota 2 перед установкой")
	}
	if prepare {
		mode, err := prepareWindowsSetup(filepath.Dir(src), local, dest)
		if err != nil {
			return err
		}
		// The prepare helper has returned and released its shutdown handle.
		// Only the wizard may launch the new client after the second stage.
		if mode != freshInstall {
			os.Exit(int(mode))
		}
		return nil
	}
	if isStudioOnline() {
		return errors.New("MorphWheels снова запущен. Повтори установку")
	}
	path, e := ensureBundle(filepath.Dir(src), local)
	if e != nil {
		return e
	}
	target := filepath.Join(path, "MorphWheels.exe")
	if err := desktopShortcut(target, withDesktop, false); err != nil {
		fatalNotice("Проверь ярлык рабочего стола. " + err.Error())
	}
	for _, v := range links {
		if err := manageShortcut(v.file, target, v.arg, false); err != nil {
			fatalNotice("Не удалось создать ярлык " + v.file + ". Папка программы · " + path)
		}
	}
	watch := choices.startup
	if err := installedStartup(config, target, watch); err != nil {
		watch = false
		fatalNotice("Не удалось изменить автозапуск. " + err.Error())
	}
	if _, err := setupGSI(dotakeys.SteamRoots(), false); err != nil {
		fatalNotice("Не удалось настроить определение матча. " + err.Error())
	}
	if choices.steam {
		if err := configureSteam(config, steamBasic); err != nil {
			steamSetupNotice(err.Error() + "\n\nПриложение установлено. Повтори настройку Steam через «Дополнительно → Настройки». Если стояла 0.9.7, сохрани её до проверки параметров запуска Dota.")
		}
	}
	// Skip elevation only for an intact binding with the same effect binary.
	micFailed := false
	_, _, _, profileErr := installedMic()
	if withMic && errors.Is(profileErr, errOtherMicOwner) {
		micFailed = true
		fatalNotice(profileErr.Error())
	} else if withMic && (forceMic || !reusableMic()) {
		if e := setupMicEffect("install"); e != nil {
			micFailed = true
			fatalNotice(e.Error() + ". Клиент установлен. Повторить можно через «Пуск → Настройка микрофона MorphWheels».")
		}
	}
	// A previously staged cable CFG must not select a different Dota input.
	if prior != nil && usesBoundMic(prior.lib.Options) && dotaClosed() {
		clearStages(file, "")
	}
	// Cancel any old driver setup request left by older installers.
	if err := os.Remove(filepath.Join(config, cablePending)); err != nil && !os.IsNotExist(err) {
		fatalNotice(err.Error())
	}
	if watch {
		if err := launchWorker(target, "-watch-dota"); err != nil {
			fatalNotice("Не удалось включить наблюдение за Dota 2. Проверь автозапуск в настройках. " + err.Error())
		}
	}
	if micFailed {
		os.Exit(3)
	} // partial success, NSIS keeps the repair path
	return nil
}
func steamSetupNotice(msg string) {
	windows.MessageBox(0, wide(msg), wide("MorphWheels · Steam"), 0x40)
}

func prepareWindowsSetup(src, local, dest string) (updateLaunch, error) {
	plan, err := planUpdate(src, dest)
	if err != nil {
		return freshInstall, err
	}
	mode := installedLaunchMode(plan, dest)
	if plan.installed {
		release, err := beginClientShutdown()
		if err != nil {
			return freshInstall, err
		}
		defer release()
		idle := func() bool { return removalIdle(dest, false) }
		legacy := func() { closeLegacyWindow(filepath.Join(dest, "MorphWheels.exe")) }
		if err = waitForUpdateExit(plan, dotaClosed, idle, legacy, 15*time.Second, 200*time.Millisecond); err != nil {
			return freshInstall, err
		}
	}
	if !dotaClosed() || isStudioOnline() {
		return freshInstall, errors.New("Dota 2 или MorphWheels снова запущены. Повтори установку")
	}
	if plan.replace != "" {
		if err = upgradePreview(src, dest, plan.replace); err != nil {
			return freshInstall, err
		}
	}
	if _, err = ensureBundle(src, local); err != nil {
		return freshInstall, err
	}
	return mode, nil
}

// The old watcher has no removal signal. Suspend only our exact Run entry.
// Its loop will exit on its own. Restore the entry even if preparation fails.
func upgradePreview(src, dest, priorHash string) (result error) {
	exe := filepath.Join(dest, "MorphWheels.exe")
	if watcherEnabled(exe) {
		if err := startupTarget(""); err != nil {
			return err
		}
		defer func() {
			if err := startupTarget(exe); err != nil {
				result = errors.Join(result, err)
				return
			}
			if result != nil && previousPreview(dest) == priorHash {
				_ = launchWorker(exe, "-watch-dota")
			}
		}()
	}
	if err := awaitRemovalIdle(dest, true); err != nil {
		return err
	}
	if !dotaClosed() {
		return errors.New("Закрой Dota 2 перед обновлением")
	}
	return replacePreview(src, dest, priorHash, os.Rename)
}
