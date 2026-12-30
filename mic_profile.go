package main

import "errors"

var errProfileUpgrade = errors.New("Версия эффекта отсутствует или устарела. Обнови его через «Пуск → Настройка микрофона MorphWheels»")

// Exit codes shared with ProfileIssue in voice/session/session.cpp.
func profileIssue(code int) error {
	switch code {
	case 22:
		return errors.New("Улучшения звука отключены. Проверь «Параметры Windows → Система → Звук → Микрофон → Улучшения звука», затем подключи микрофон заново")
	case 23:
		return errProfileUpgrade
	case 24:
		return errors.New("Сохранённый вход недоступен. Подключи тот же микрофон или выбери другой через «Пуск → Настройка микрофона MorphWheels»")
	case 25:
		return errors.New("Регистрация эффекта повреждена или не завершена. Открой «Пуск → Настройка микрофона MorphWheels»")
	}
	return nil
}

func configureWizardMic(present, force bool, inspect func() error, approve func() bool, install func() error) error {
	if present && !force {
		err := inspect()
		if !errors.Is(err, errProfileUpgrade) || !approve() {
			return err
		}
	}
	return install()
}
