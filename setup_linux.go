package main

import (
	"example.com/gachiduo/internal/dotakeys"
	"fmt"
)

func installation(remove bool, flags string) error {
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
