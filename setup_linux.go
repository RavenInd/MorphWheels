package main

import (
	"example.com/gachiduo/internal/dotakeys"
	"fmt"
	"strings"
)

func installation(remove bool, flags string) error {
	if !remove {
		switch {
		case flags == "nix-packs":
			return installedLibrary(false)
		case flags == "nix-auto":
			return nixConfigure(true, "")
		case flags == "nix-status":
			return nixConfigure(false, "")
		case strings.HasPrefix(flags, "nix-auto-"):
			id := strings.TrimPrefix(flags, "nix-auto-")
			if validSteamID.MatchString(id) {
				return nixConfigure(true, id)
			}
		case flags == "nix-remove":
			if err := nixRemove(); err != nil {
				return err
			}
			return installedLibrary(true)
		}
	}
	if remove && flags == "" {
		if gameRunning() || isStudioOnline() {
			return fmt.Errorf("Сначала закрой игру и MorphWheels")
		}
		if _, err := setupGSI(dotakeys.SteamRoots(), true); err != nil {
			return err
		}
		return installedLibrary(true)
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
