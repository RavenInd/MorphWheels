package main

// Only these fixed failure codes, never graph properties, enter the diagnostic file.
type routeFailure struct {
	code, detail string
	retry        bool
}

func (r *routeFailure) Error() string { return r.code + " · " + r.detail }
func routeFail(code, detail string, retry bool) *routeFailure {
	return &routeFailure{code, detail, retry}
}
func helperProblem(exit int) error {
	switch exit {
	case 2:
		return routeFail("MV02", "Неверный формат данных клипа или адрес порта", false)
	case 3:
		return routeFail("MV03", "Не удалось открыть выход PipeWire", false)
	case 4:
		return routeFail("MV04", "Целевое подключение не подтверждено", false)
	case 5:
		return routeFail("MV05", "Игра закрыла либо сменила аудиопоток", false)
	case 6:
		return routeFail("MV06", "Изменились порты или подключение микрофона", false)
	case 7:
		return routeFail("MV07", "Не удалось создать дополнительное соединение с входом Dota", false)
	case 8:
		return routeFail("MV08", "PipeWire не запустил передачу звука", false)
	case 9:
		return routeFail("MV09", "Передача аудиоданных не завершена", false)
	case 10:
		return routeFail("MV10", "Неподдерживаемая частота или размер блока PipeWire", false)
	case 11:
		return routeFail("MV11", "Сервер PipeWire отклонил поток или разорвал соединение", false)
	default:
		return routeFail("MV00", "Неожиданное завершение MorphVoice", false)
	}
}
