package main

// Only stable, non-identifying values enter the clipboard and JSON reports.
// A foreground change cannot tell us which shortcut the user pressed.
var stopReasons = map[string][2]string{
	"focus_lost":          {"Окно потеряло фокус", "Window lost focus"},
	"escape":              {"Нажат Esc", "Esc pressed"},
	"match_unconfirmed":   {"Нет подтверждения матча", "Match no longer confirmed"},
	"surface_unavailable": {"Не удалось проверить окно игры", "Game window unavailable"},
	"bounds_changed":      {"Изменились границы окна игры", "Game window bounds changed"},
	"display_changed":     {"Изменился экран", "Display changed"},
	"overlay_unavailable": {"Колесо недоступно", "Overlay unavailable"},
	"mic_disconnected":    {"Микрофон отключён или не готов", "Microphone disconnected or unavailable"},
	"paused":              {"Включена пауза", "Paused"},
	"output_warning":      {"Изменился аудиовыход", "Audio output warning"},
	"settings_changed":    {"Изменились настройки или клавиши", "Settings or keys changed"},
	"second_shortcut":     {"Нажата другая клавиша колеса", "Another wheel shortcut pressed"},
	"new_clip":            {"Выбрана новая фраза", "New clip selected"},
	"timeout":             {"Истекло время воспроизведения", "Playback timed out"},
	"wheel_timeout":       {"Истекло время выбора", "Wheel timed out"},
	"client_exit":         {"Клиент закрывается", "Client closing"},
	"stop":                {"Команда остановки", "Stop requested"},
}

func englishOrLocalStop(english bool, reason string) string {
	text, ok := stopReasons[reason]
	if !ok {
		text = stopReasons["stop"]
	}
	if english {
		return "Stopped · " + text[1]
	}
	return "Остановлено · " + text[0]
}
