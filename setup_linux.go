package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"example.com/gachiduo/internal/dotakeys"
)

func installation(remove bool, flags string) error {
	if !remove {
		switch {
		case flags == "nix-packs":
			return installedLibrary()
		case flags == "nix-auto":
			return nixConfigure(true, "")
		case flags == "nix-status":
			return nixConfigure(false, "")
		case strings.HasPrefix(flags, "nix-auto-"):
			id := strings.TrimPrefix(flags, "nix-auto-")
			if validSteamID.MatchString(id) {
				return nixConfigure(true, id)
			}
		case flags == "nix-remove" || flags == "nix-remove-keep":
			return removeLinux(flags == "nix-remove-keep", nixRemove)
		}
	}
	if remove && flags == "" {
		return removeLinux(false, func() error {
			_, err := setupGSI(dotakeys.SteamRoots(), true)
			return err
		})
	}
	return fmt.Errorf("Для NixOS используй пакет Nix")
}

func systemUsesCable() bool    { return false }
func openSoundSettings() error { return fmt.Errorf("Доступно только в Windows") }
func (s *Studio) changeDota(undo, first bool) (string, error) {
	return "", fmt.Errorf("Доступно в Windows")
}
func (s *Studio) refreshRelay() {}
func dotaClosed() bool          { return true }

func initMatchGate() *matchGate {
	token, e := setupGSI(dotakeys.SteamRoots(), false)
	if e != nil {
		return &matchGate{problem: "Ошибка GSI · " + e.Error()}
	}
	return &matchGate{token: token}
}
func launchDota() error {
	return fmt.Errorf("Совместный запуск поддерживается в Windows")
}
func watchDota() error                                             { return launchDota() }
func (s *Studio) startGameSession(play, join bool) error           { return nil }
func (s *Studio) repairSteam() (string, error)                     { return "", fmt.Errorf("Доступно в Windows") }
func cleanupTemporary(id string, r voiceBackup)                    {}
func steamLinkStatus() string                                      { return "Доступно в Windows" }
func (s *Studio) toggleSteam(mode steamLaunchMode) (string, error) { return "", launchDota() }

func retainStage(id, record string, r voiceBackup) bool { return false }

func removingInstalledClient() bool { return false }

// Steam changes only happen after the library can be cleaned or the user
// explicitly elected to keep both generations untouched.
func removeLinux(keep bool, removeIntegration func() error) error {
	if gameRunning() {
		return fmt.Errorf("Сначала закрой игру и MorphWheels")
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	return withLibraryLock(func() error {
		if keep {
			fmt.Println("! Файлы библиотеки оставлены без изменений.")
			return removeIntegration()
		}
		plan, err := prepareLibraryChange(filepath.Join(root, "GachiDuo", "library.json"), true)
		if err != nil {
			fmt.Println("MW_LIBRARY=keep")
			return fmt.Errorf("Не удалось подготовить очистку библиотеки. Для удаления с сохранением обоих файлов используй --uninstall-keep-library. %w", err)
		}
		defer plan.close()
		if err = removeIntegration(); err != nil {
			return err
		}
		return plan.publish(os.Rename)
	})
}
