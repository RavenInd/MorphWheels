//go:build linux && amd64

// A standalone Wayland front end. Nix and the shell backend run only after
// confirmation. No runtime libraries, browser, XWayland or terminal required.
package main

import (
	"bufio"
	"context"
	"embed"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

//go:embed resources/*
var bundle embed.FS

const (
	width  = 664
	height = 492
	scale  = 2
	flag   = "-gamestateintegration"
)

type change struct {
	line string
	done bool
	err  error
}
type button struct {
	rect      image.Rectangle
	id, label string
	primary   bool
}
type model struct {
	session, selected             string
	page, job, stage, note, title string
	login, steam                  string
	profiles                      []string
	index                         int
	output, rows                  []string
	buttons                       []button
	updates                       chan change
	mouse                         image.Point
	focus, scroll, tick           int
	pressed                       string
	dirty, quit, failed           bool
	differentPackage, offerKeep   bool
	started                       time.Time
}

func pathTo(file string) string {
	base := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(base) {
		base = filepath.Join(os.Getenv("HOME"), ".local/state")
	}
	return filepath.Join(base, "morphwheels-nixos/current/bin", file)
}
func exists() bool {
	info, err := os.Stat(pathTo("morphwheels"))
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
}
func (m *model) home() {
	if !exists() {
		m.differentPackage = false
		m.show("welcome")
	} else if m.differentPackage {
		m.show("upgrade")
	} else {
		m.show("ready")
	}
}
func (m *model) show(page string) {
	m.page = page
	m.buttons = nil
	m.focus = -1
	m.scroll = 0
	m.pressed = ""
	m.note = ""
	m.dirty = true
	add := func(x, y, w, h int, id, label string, accent bool) {
		m.buttons = append(m.buttons, button{image.Rect(x, y, x+w, y+h), id, label, accent})
	}
	primary := func(id, label string) { add(402, 402, 220, 52, id, label, true) }
	left := func(id, label string) { add(42, 402, 174, 52, id, label, false) }
	switch page {
	case "welcome":
		primary("install", "Установить")
		left("exit", "Отмена")
	case "upgrade":
		primary("repair", "Обновить до 0.22.0")
		left("tools", "Управление")
		add(42, 306, 285, 44, "launch", "Открыть текущую версию", false)
	case "ready":
		primary("launch", "Открыть клиент")
		left("tools", "Управление")
		if m.steam == "multiple" && len(m.profiles) > 1 {
			add(42, 303, 204, 42, "profiles", "Выбрать профиль", false)
		} else if m.steam != "on" || m.login == "blocked" {
			label := "Повторить"
			if m.steam == "upgrade" {
				label = "Обновить"
			} else if m.steam == "pending" {
				label = "Настроить"
			}
			add(42, 303, 185, 42, "configure", label, false)
		}
		if m.steam == "custom" || m.steam == "write" {
			add(251, 303, 226, 42, "copy", "Копировать флаг", false)
		}
	case "profiles":
		left("home", "Назад")
		primary("configure", "Настроить")
		add(400, 226, 197, 42, "next", "Другой профиль", false)
	case "tools":
		add(42, 170, 278, 64, "check", "Проверить систему", false)
		add(344, 170, 278, 64, "keys", "Назначить клавиши", false)
		add(42, 252, 278, 64, "repair", "Переустановить", false)
		add(344, 252, 278, 64, "remove", "Удалить приложение", false)
		primary("home", "Готово")
	case "keep":
		left("tools", "Отмена")
		primary("uninstallKeep", "Удалить программу")
	case "remove":
		left("tools", "Отмена")
		primary("uninstall", "Удалить")
	case "result":
		primary("home", "Готово")
		if exists() {
			left("tools", "Управление")
		}
	}
	if page != "busy" {
		add(591, 23, 40, 40, "close", "×", false)
	}
}
func (m *model) hit() string {
	for _, b := range m.buttons {
		if m.mouse.In(b.rect) {
			return b.id
		}
	}
	return ""
}
func (m *model) key(code int) {
	switch code {
	case 1:
		m.act("close")
	case 15:
		if len(m.buttons) > 0 {
			m.focus = (m.focus + 1) % len(m.buttons)
			m.dirty = true
		}
	case 28, 57, 96:
		if m.focus >= 0 && m.focus < len(m.buttons) {
			m.act(m.buttons[m.focus].id)
		}
	case 103, 104:
		m.moveLog(-3)
	case 108, 109:
		m.moveLog(3)
	}
}
func (m *model) moveLog(n int) {
	if m.page == "result" {
		m.scroll = max(0, min(m.scroll+n, len(m.rows)-8))
		m.dirty = true
	}
}
func (m *model) act(id string) {
	if m.page == "busy" {
		return
	}
	switch id {
	case "exit":
		m.quit = true
	case "close":
		switch m.page {
		case "remove", "keep":
			m.show("tools")
		case "tools", "result", "profiles":
			m.home()
		default:
			m.quit = true
		}
	case "home":
		m.home()
	case "next":
		if len(m.profiles) > 0 {
			m.index = (m.index + 1) % len(m.profiles)
			m.dirty = true
		}
	case "tools", "remove", "profiles":
		m.show(id)
	case "copy", "check", "keys", "launch", "install", "repair", "uninstall", "uninstallKeep", "configure", "status":
		m.offerKeep = false
		selection := ""
		if id == "configure" {
			selection = m.selected
		} else if id == "install" || id == "repair" || id == "status" {
			m.selected = ""
		}
		if m.page == "profiles" && m.index < len(m.profiles) && id == "configure" {
			selection = m.profiles[m.index]
			m.selected = selection
		}
		if id == "status" || id == "configure" || id == "install" || id == "repair" {
			m.session = ""
			m.steam = "pending"
			m.login = ""
			m.profiles = nil
			m.index = 0
		}
		m.job = id
		m.stage = "Выполняем запрос"
		if id == "install" || id == "repair" {
			m.stage = "Проверяем файлы"
		}
		m.output = nil
		m.failed = false
		m.started = time.Now()
		m.show("busy")
		go func() {
			e := run(id, selection, func(line string) { m.updates <- change{line: line} })
			m.updates <- change{done: true, err: e}
		}()
	}
}

var headings = map[string]string{
	"configure": "Настраиваем Steam и вход", "status": "Проверяем настройки",
	"copy": "Копируем параметр", "check": "Проверяем систему", "keys": "Назначаем клавиши",
	"launch": "Запускаем MorphWheels", "install": "Устанавливаем MorphWheels",
	"repair": "Обновляем установку", "uninstall": "Удаляем приложение", "uninstallKeep": "Удаляем приложение",
}

func (m *model) update(v change) {
	m.dirty = true
	if !v.done {
		s := strings.TrimSpace(v.line)
		if m.job == "uninstall" && s == "MW_LIBRARY=keep" {
			m.offerKeep = true
			return
		}
		if m.job == "status" && s == "MW_PACKAGE=different" {
			m.differentPackage = true
			return
		}
		if val, ok := strings.CutPrefix(s, "MW_SESSION="); ok {
			m.session = val
			switch val {
			case "closing":
				m.stage = "Ждём выхода из Steam"
			case "editing":
				m.stage = "Сохраняем параметры Dota 2"
			case "opening":
				m.stage = "Снова запускаем Steam"
			case "restored":
				m.stage = "Steam запущен"
			}
			return
		}
		if val, ok := strings.CutPrefix(s, "MW_LOGIN="); ok {
			m.login = val
			return
		}
		if val, ok := strings.CutPrefix(s, "MW_STEAM="); ok {
			m.steam = val
			if val == "multiple" {
				m.selected = ""
			}
			return
		}
		if val, ok := strings.CutPrefix(s, "MW_PROFILE="); ok {
			if !slices.Contains(m.profiles, val) {
				m.profiles = append(m.profiles, val)
			}
			return
		}
		if r := []rune(s); len(r) > 550 {
			s = string(r[:550]) + "…"
		}
		if s == "" || strings.HasPrefix(s, "MorphWheels   ") {
			return
		}
		if len(m.output) == 160 {
			m.output = m.output[1:]
		}
		m.output = append(m.output, s)
		switch {
		case strings.Contains(s, "Целостность"):
			m.stage = "Файлы проверены"
		case strings.Contains(s, "Подготавливаю"):
			m.stage = "Получаем зависимости через Nix"
		case strings.Contains(s, "пакетов:"):
			m.stage = "Загружаем зависимости · " + strings.TrimSpace(s[strings.LastIndex(s, ":")+1:]) + " пак."
		case strings.Contains(s, "Проверяю приложение"):
			m.stage = "Проверяем клиент и звук"
		case strings.Contains(s, "Стандартная библиотека"):
			m.stage = "Добавляем ярлык в меню приложений"
		case strings.Contains(s, "Настраиваю Steam"):
			m.stage = "Настраиваем Steam и автозапуск"
		case strings.Contains(s, "Установлено"):
			m.stage = "Проверяем окружение Hyprland"
		}
		return
	}
	m.failed = v.err != nil
	if m.failed && m.offerKeep && m.job == "uninstall" {
		m.show("keep")
		return
	}
	if !m.failed {
		switch m.job {
		case "status":
			if m.differentPackage {
				m.show("upgrade")
			} else {
				m.show("ready")
			}
			return
		case "install", "repair", "configure":
			m.differentPackage = false
			m.show("ready")
			return
		case "launch":
			m.quit = true
			return
		case "copy":
			m.show("ready")
			m.note = "Скопировано"
			return
		case "uninstall", "uninstallKeep":
			m.title = "Приложение удалено"
		case "keys":
			m.title = "Клавиши Hyprland"
		case "check":
			m.title = "Результат проверки"
		}
	} else {
		m.title = "Не удалось завершить"
		if len(m.output) == 0 || (m.job != "keys" && !strings.Contains(strings.Join(m.output, " "), "Ошибка ·")) {
			m.output = append(m.output, v.err.Error())
		}
	}
	m.rows = nil
	for _, s := range m.output {
		m.rows = append(m.rows, wrap(readable(s), 14, 535)...)
	}
	if len(m.rows) == 0 {
		m.rows = []string{"Готово."}
	}
	m.show("result")
	if m.failed || m.job == "check" {
		m.moveLog(len(m.rows))
	}
}

// Translate the CLI backend's diagnostic lines for the short result view.
func readable(s string) string {
	switch {
	case strings.HasPrefix(s, "PASS offline"):
		return "Стандартная библиотека прошла проверку."
	case strings.HasPrefix(s, "PASS "):
		return ""
	case strings.HasPrefix(s, "✓ "):
		return "Готово · " + strings.TrimPrefix(s, "✓ ")
	case strings.HasPrefix(s, "Временные глобальные"):
		return "Назначения действуют до перезагрузки конфига Hyprland."
	case strings.HasPrefix(s, "Убери -gamestateintegration"):
		return "Убери параметр запуска из Steam, если он был нужен только для теста. Временные клавиши сбросятся после перезагрузки конфига Hyprland."
	}
	for _, k := range []string{"F7", "F8", "F10", "F11"} {
		if !strings.HasPrefix(s, k+" ") {
			continue
		}
		switch {
		case strings.Contains(s, "привязка уже есть"):
			return k + " · уже назначена. Оставили без изменений."
		case strings.Contains(s, "клавиша свободна"):
			return k + " · свободна для назначения."
		case strings.HasPrefix(s, k+" → "):
			return k + " · назначена."
		case strings.Contains(s, "не зарегистрирована"):
			return "! " + k + " · открой клиент и разреши горячие клавиши."
		case strings.Contains(s, "отклонил"):
			return "! " + k + " · Hyprland отклонил назначение."
		}
	}
	return s
}

func run(id, selection string, emit func(string)) error {
	if id == "copy" {
		ctx, stop := context.WithTimeout(context.Background(), 4*time.Second)
		defer stop()
		tool := pathTo("morphwheels-copy")
		if _, e := os.Stat(tool); e != nil {
			tool = "wl-copy"
		}
		cmd := exec.CommandContext(ctx, tool, "--type", "text/plain")
		cmd.Stdin = strings.NewReader(flag)
		if err := cmd.Run(); err != nil {
			return errors.New("Скопируй параметр вручную  " + flag)
		}
		return nil
	}
	arg := map[string]string{"configure": "--configure", "status": "--status", "install": "--no-launch", "repair": "--no-launch", "keys": "--keys", "check": "--check", "launch": "--start", "uninstall": "--uninstall", "uninstallKeep": "--uninstall-keep-library"}[id]
	if arg == "" {
		return errors.New("Неизвестное действие")
	}
	if os.Geteuid() == 0 {
		return errors.New("Запусти установщик от обычного пользователя.")
	}
	if id == "install" || id == "repair" {
		if _, err := exec.LookPath("nix-build"); err != nil {
			return errors.New("Не найден nix-build. Нужен NixOS с установленным Nix.")
		}
	}
	data, e := bundle.ReadFile("resources/setup.run")
	if e != nil {
		return errors.New("В установщике отсутствует пакет MorphWheels.")
	}
	dir, e := os.MkdirTemp("", "morphwheels-setup-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "setup.run")
	if e = os.WriteFile(script, data, 0600); e != nil {
		return e
	}
	cmd := exec.Command("bash", "--", script, arg)
	if id == "configure" && selection != "" {
		cmd.Args = append(cmd.Args, selection)
	}
	cmd.Env = slices.DeleteFunc(os.Environ(), func(s string) bool { return strings.HasPrefix(s, "BASH_ENV=") || strings.HasPrefix(s, "ENV=") })
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	cmd.Stderr = cmd.Stdout
	if e = cmd.Start(); e != nil {
		return e
	}
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for scanner.Scan() {
		emit(scanner.Text())
	}
	pipe.Close()
	e = cmd.Wait()
	if scanner.Err() != nil {
		return scanner.Err()
	}
	if e != nil {
		return errors.New("Действие прервано. Подробности приведены выше.")
	}
	return nil
}

func main() {
	if os.Getenv("WAYLAND_DISPLAY") == "" && os.Getenv("WAYLAND_SOCKET") == "" {
		os.Setenv("WAYLAND_DISPLAY", "wayland-0")
	}
	if dir := os.Getenv("PATH"); dir != "" {
		os.Setenv("PATH", dir+":/run/current-system/sw/bin")
	} else {
		os.Setenv("PATH", "/run/current-system/sw/bin:/usr/bin:/bin")
	}
	m := &model{updates: make(chan change, 32), mouse: image.Pt(-1, -1)}
	m.home()
	if m.page == "ready" {
		m.act("status")
	}
	if e := display(m); e != nil {
		msg := "Не удалось открыть окно. Запусти установщик в сеансе Wayland."
		fmt.Fprintln(os.Stderr, msg, e)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "notify-send", "MorphWheels", msg).Run()
		os.Exit(1)
	}
}
