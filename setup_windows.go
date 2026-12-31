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
	// NSIS calls commit only after writing the uninstaller, its registry
	// entry and the requested settings. SetupPending remains set until success.
	if !remove && flags == "commit" {
		if !mutexPresent(updateName) {
			return errors.New("Открой мастер установки MorphWheels")
		}
		return withLibraryLock(func() error {
			return finalizeUpdate(filepath.Join(base, "GachiDuo", "library.json"), func() error {
				return commitPreview(filepath.Dir(src), dest)
			})
		})
	}
	shortcut := filepath.Join(base, "Microsoft", "Windows", "Start Menu", "Programs", "MorphWheels.lnk")
	playShortcut := filepath.Join(filepath.Dir(shortcut), "Dota 2 + MorphWheels.lnk")
	micShortcut := filepath.Join(filepath.Dir(shortcut), "Настройка микрофона MorphWheels.lnk")
	if !remove && flags != "prepare" && isStudioOnline() {
		return fmt.Errorf("Заверши MorphWheels через значок в трее и повтори попытку")
	}
	var cleanup *libraryPlan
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
		cleanup, err = removalLibrary(filepath.Join(base, "GachiDuo", "library.json"), func(problem error) bool {
			message := "Не удалось подготовить очистку стандартных паков.\n\n" + problem.Error() + "\n\nУдалить MorphWheels, оставив library.json и library.json.bak без изменений? Выбери «Нет», чтобы отменить удаление."
			answer, e := windows.MessageBox(0, wide(message), wide("MorphWheels · Библиотека"), windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_DEFBUTTON2)
			return e == nil && answer == 6
		})
		if err != nil {
			return fmt.Errorf("Удаление отменено. Библиотека сохранена. %w", err)
		}
		if cleanup != nil {
			defer cleanup.close()
		}
		if err := retireBeforeRemoval(dest); err != nil {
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
		// Resolve launch options before touching the system effect or Run.
		// A refused Steam restart cancels removal. Other failures permit an
		// explicit opt-out, with No as the default and all unresolved records kept.
		if err := uninstallSteam(config); err != nil {
			if errors.Is(err, errSteamDeclined) {
				return errors.New("Удаление отменено. Чтобы вернуть параметры запуска без перезапуска, закрой Steam и повтори удаление")
			}
			message := "Не все параметры запуска Dota 2 удалось вернуть.\n\n" + err.Error() + "\n\nЖурналы сохранены в " + config + ". Нажми «Нет», чтобы остановить удаление и повторить его позже. Удалить MorphWheels, оставив эти настройки Steam?"
			answer, e := windows.MessageBox(0, wide(message), wide("MorphWheels · Steam"), windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_DEFBUTTON2)
			if e != nil || answer != 6 {
				return errors.New("Удаление остановлено. Закрой Steam, проверь указанные профили и повтори удаление")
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
		if err := removeWatcher(installedLauncher()); err != nil {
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
		if cleanup != nil {
			if err := withLibraryLock(func() error { return cleanup.publish(os.Rename) }); err != nil {
				return err
			}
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
		mode, err := prepareWindowsSetup(filepath.Dir(src), local, dest, file)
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
		// A failed Run write must not commit a pending preview.
		if pending, e := readPreview(dest); e != nil || pending != nil {
			return fmt.Errorf("Не удалось изменить автозапуск. Повтори установку. %w", err)
		}
		watch = false
		fatalNotice("Не удалось изменить автозапуск. " + err.Error())
	}
	if _, err := setupGSI(dotakeys.SteamRoots(), false); err != nil {
		fatalNotice("Не удалось настроить определение матча. " + err.Error())
	}
	if choices.steam {
		if choices.dota && prior != nil && prior.lib.insertUsed() {
			choices.dota = false
			steamSetupNotice(insertConflict.Error())
		}
		if err := configureSteam(config, steamBasic, choices.dota); err != nil {
			steamSetupNotice(err.Error() + "\n\nПриложение установлено. Для переподключения через Dota повтори установку с настройкой Steam и свободной Insert. Если стояла 0.9.7, сохрани её до проверки параметров запуска Dota.")
		}
	}
	micFailed := false
	if withMic {
		_, _, present, profileErr := installedMic()
		if forceMic && present && !errors.Is(profileErr, errOtherMicOwner) {
			// Explicit repair of an incomplete installation owned by this account.
			profileErr = nil
		}
		if profileErr == nil {
			profileErr = configureWizardMic(present, forceMic, inspectMicProfile, func() bool {
				return askDialog(errProfileUpgrade.Error() + "\n\nОбновить эффект сейчас? Windows запросит права администратора.")
			}, func() error { return setupMicEffect("install") })
		}
		if profileErr != nil {
			micFailed = true
			fatalNotice(profileErr.Error() + ". Клиент установлен.")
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

func prepareWindowsSetup(src, local, dest, file string) (launch updateLaunch, result error) {
	plan, err := planUpdate(src, dest)
	if err != nil {
		return freshInstall, err
	}
	mode := installedLaunchMode(plan, dest)
	if plan.pending != nil {
		mode = plan.pending.Mode
	} else if plan.replace != "" {
		// Record the exact previous launch state before signaling the client
		// or temporarily removing its Run entry.
		plan.pending, err = beginPreview(src, dest, plan.replace, mode, watcherEnabled(filepath.Join(dest, "MorphWheels.exe")))
		if err != nil {
			return freshInstall, err
		}
	}
	if tx := plan.pending; tx != nil {
		defer func() {
			// A normal cancellation with a fully restored old package needs no
			// recovery. A failed rollback or suspended watcher keeps its record.
			if result == nil || (tx.Watch && !watcherEnabled(filepath.Join(dest, "MorphWheels.exe"))) {
				return
			}
			if current, e := previewDigest(dest); e == nil && current == tx.Before {
				result = errors.Join(result, tx.finish(src, dest, true))
			}
		}()
	}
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
	// Dry-run after the old client finishes its final save. A migration
	// error must not change the executable or the user's Run entry.
	planLibrary, err := prepareLibraryChange(file, false)
	if err != nil {
		return freshInstall, fmt.Errorf("Проверь библиотеку перед обновлением. %w", err)
	}
	planLibrary.close()
	if plan.replace != "" {
		if err = upgradePreview(src, dest, plan.pending); err != nil {
			return freshInstall, err
		}
	}
	if _, err = ensureBundle(src, local); err != nil {
		return freshInstall, err
	}
	return mode, nil
}

// The watcher exits when its exact Run entry disappears. On retry that
// entry may already be absent. Never point it at an incomplete bundle.
func upgradePreview(src, dest string, tx *previewTxn) (result error) {
	exe := filepath.Join(dest, "MorphWheels.exe")
	watching := watcherEnabled(exe)
	if watching {
		if err := removeWatcher(exe); err != nil {
			return err
		}
	}
	defer func() {
		if !watching && !tx.Watch {
			return
		}
		digest, err := previewDigest(dest)
		if err != nil || (digest != tx.Before && digest != tx.After) {
			return
		}
		if err = restoreWatcher(exe); err != nil {
			result = errors.Join(result, err)
		} else if result != nil && digest == tx.Before && watcherEnabled(exe) {
			_ = launchWorker(exe, "-watch-dota")
		}
	}()
	if err := awaitRemovalIdle(dest, true); err != nil {
		return err
	}
	if !dotaClosed() {
		return errors.New("Закрой Dota 2 перед обновлением")
	}
	return tx.publish(src, dest, os.Rename)
}
