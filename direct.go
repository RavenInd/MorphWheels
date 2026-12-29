package main

import (
	"bytes"
	"context"
	"errors"
	"example.com/gachiduo/internal/audio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type directInfo struct {
	Authorized                 bool
	Name, ID, Hardware, Detail string
	Ready                      bool
}

func captureChoice(dev []audio.Endpoint, override, system, selected string) (audio.Endpoint, error) {
	want := override
	if want == "" || want == "#OS_Default_Device" {
		want = system
	}
	hit := audio.Endpoint{}
	if selected != "" {
		want = selected
	}
	if want == "" {
		return hit, errors.New("Системный вход не определён")
	}
	for _, d := range dev {
		if !d.Input || d.ID == "" || (!strings.EqualFold(want, d.ID) && !strings.EqualFold(want, d.Name)) {
			continue
		}
		if strings.Contains(strings.ToLower(d.Name), "cable") || strings.Contains(strings.ToLower(d.Name), "voicemeeter") {
			return audio.Endpoint{}, errors.New("В игре выбран виртуальный кабель. Сначала верни прежний микрофон")
		}
		if hit.ID != "" {
			return audio.Endpoint{}, errors.New("Найдено несколько микрофонов с одинаковым названием")
		}
		hit = d
	}
	if hit.ID == "" {
		return hit, errors.New("Выбери микрофон, который уже используется в Dota")
	}
	return hit, nil
}
func resolveCapture(dev []audio.Endpoint, config, system, selected string, active []string) (audio.Endpoint, string, error) {
	source := "Настройки Dota"
	if config == "" || config == "#OS_Default_Device" {
		source = "Системный вход связи · предположение"
	}
	if selected != "" {
		source = "Выбран вручную"
	}
	if len(active) > 1 {
		return audio.Endpoint{}, "", errors.New("У Dota несколько активных входов. Оставь один для передачи")
	}
	if len(active) == 1 {
		if !captureID.MatchString(active[0]) || (selected != "" && !strings.EqualFold(selected, active[0])) {
			return audio.Endpoint{}, "", errors.New("Выбранный вход не совпадает с активным микрофоном Dota")
		}
		selected = active[0]
		source = "Активный вход Dota"
	}
	d, e := captureChoice(dev, config, system, selected)
	return d, source, e
}
func voiceTool(name string) (string, error) {
	exe, e := os.Executable()
	if e != nil {
		return "", e
	}
	path := filepath.Join(filepath.Dir(exe), name)
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() {
		return "", errors.New("Модуль MorphVoice не найден рядом с программой")
	}
	return path, nil
}
func voiceSend(ctx context.Context, path string, args []string, pcm []byte) error {
	if len(pcm) == 0 || len(pcm) > 960000 || len(pcm)%2 != 0 {
		return errors.New("Неверный размер клипа")
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdin = bytes.NewReader(pcm)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if ex, ok := err.(*exec.ExitError); ok && ex.ExitCode() == 6 && len(args) == 2 {
			return errors.New("Клип остановлен. Закрой другие приложения записи и проверь голосовой чат Dota")
		}
		return errors.New("Нет активного соединения с микрофоном игры. Проверь голосовой чат и раздел «Звук»")
	}
	return nil
}
