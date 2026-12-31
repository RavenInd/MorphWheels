package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"example.com/gachiduo/internal/micguard"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const arp = `Software\Microsoft\Windows\CurrentVersion\Uninstall\MorphWheels`
const mic = `SOFTWARE\MorphWheelsMic21`
const keyAccess = registry.QUERY_VALUE | registry.WOW64_64KEY

func alert(s string, flags uint32) bool {
	msg, e := windows.UTF16PtrFromString(s)
	if e != nil {
		return false
	}
	title, _ := windows.UTF16PtrFromString("MorphWheels · Build32 · Проверка установки")
	result, e := windows.MessageBox(0, msg, title, flags)
	return e == nil && result == 1 // IDOK
}

func registration(dest string) string {
	k, e := registry.OpenKey(registry.CURRENT_USER, arp, keyAccess)
	if errors.Is(e, registry.ErrNotExist) {
		return "нет"
	}
	if e != nil {
		return "нет доступа"
	}
	defer k.Close()
	dir, _, _ := k.GetStringValue("InstallLocation")
	cmd, _, _ := k.GetStringValue("UninstallString")
	if !strings.EqualFold(dir, dest) || !strings.EqualFold(cmd, `"`+filepath.Join(dest, "Uninstall.exe")+`"`) {
		return "другой путь или версия"
	}
	pending, _, e := k.GetIntegerValue("SetupPending")
	if e != nil {
		return "SetupPending недоступен"
	}
	if v, _, e := k.GetIntegerValue("RemovalReady"); e == nil && v == 1 {
		return "ожидание завершения удаления"
	}
	switch pending {
	case 0:
		return "оформлена"
	case 1:
		return "установка не завершена"
	case 3:
		return "настройка микрофона не завершена"
	}
	return "неизвестное состояние"
}

func profile() (string, string) {
	k, e := registry.OpenKey(registry.LOCAL_MACHINE, mic, keyAccess)
	if errors.Is(e, registry.ErrNotExist) {
		return "нет", ""
	}
	if e != nil {
		return "нет доступа", ""
	}
	defer k.Close()
	user, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return "не определён владелец", ""
	}
	owner, _, _ := k.GetStringValue("Owner")
	sid, _, _ := k.GetStringValue("Account")
	if owner != "{B13D2B68-3421-477A-B66E-6E5D2D2902F9}" || sid == "" {
		return "не опознан", ""
	}
	if sid != user.User.Sid.String() {
		return "другая учётная запись", ""
	}
	endpoint, _, _ := k.GetStringValue("Endpoint")
	state, _, e := k.GetIntegerValue("Installed")
	if e != nil || state != 1 || endpoint == "" {
		return "не завершён", ""
	}
	return "зарегистрирован", endpoint
}

func rollback() string {
	k, e := registry.OpenKey(registry.LOCAL_MACHINE, mic+"Rollback", keyAccess)
	if errors.Is(e, registry.ErrNotExist) {
		return "нет"
	}
	if e != nil {
		return "нет доступа"
	}
	k.Close()
	return "есть"
}

func watcher(dest string) string {
	k, e := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, keyAccess)
	if errors.Is(e, registry.ErrNotExist) {
		return "нет"
	}
	if e != nil {
		return "нет доступа"
	}
	defer k.Close()
	v, typ, e := k.GetStringValue("GachiDuo")
	if errors.Is(e, registry.ErrNotExist) {
		return "нет"
	}
	if e != nil {
		return "не распознан"
	}
	if typ == registry.SZ && strings.EqualFold(v, `"`+filepath.Join(dest, "MorphWheels.exe")+`" -watch-dota`) {
		return "включён"
	}
	return "другая команда"
}

func run() error {
	local, roam := os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA")
	if !filepath.IsAbs(local) || !filepath.IsAbs(roam) || len(expected) != 64 || len(previous) != 64 {
		return fmt.Errorf("Не найдены папки профиля Windows или контрольные суммы сборок")
	}
	base := filepath.Join(local, "MorphWheels")
	dest := filepath.Join(base, "0.22.0")
	pack := filepath.Join(roam, "GachiDuo", "library.json")
	var log strings.Builder
	log.WriteString("MorphWheels · Build32 Setup Check · Windows x64\r\nПроверка файлов и регистрации. Работа звука и содержимое паков не проверялись.\r\n")
	if err := micguard.SelfTest(); err != nil {
		fmt.Fprintf(&log, "Проверка блокировки на временном файле · не подтверждена · %s\r\n", err)
	} else {
		log.WriteString("Проверка блокировки на временном файле · ОК\r\n")
	}
	var first string
	for i := 1; i <= 12; i++ {
		files := payload(dest)
		state, endpoint := profile()
		if i == 1 {
			first = endpoint
		}
		if first != "" && i > 1 && endpoint != "" {
			if strings.EqualFold(endpoint, first) {
				state += " · тот же вход"
			} else {
				state += " · другой вход"
			}
		}
		fmt.Fprintf(&log, "\r\n%d · %s · Файлы · %s\r\n", i, time.Now().Format("15:04:05"), files)
		fmt.Fprintf(&log, "Запись Windows · %s · деинсталлятор · %s\r\n", registration(dest), fileState(filepath.Join(dest, "Uninstall.exe"), false))
		fmt.Fprintf(&log, "Профиль микрофона · %s · резерв замены · %s\r\n", state, rollback())
		fmt.Fprintf(&log, "Автозапуск · %s · библиотека · %s · журнал обновления · %s\r\n", watcher(dest), fileState(pack, false), fileState(filepath.Join(base, ".preview-0.22.0"), true))
		if i == 12 || !alert(fmt.Sprintf("Снимок %d сохранён в памяти.\n%s\n\nОставь это окно открытым. Выполни нужную операцию в другом окне и дождись завершения мастера.\n\nОК — снять состояние ещё раз.\nОтмена — завершить и открыть локальный отчёт.\n\nУтилита не меняет установку и не отправляет отчёт.", i, files), windows.MB_OKCANCEL|windows.MB_ICONINFORMATION) {
			break
		}
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return e
	}
	dir := filepath.Join(home, "MorphWheels")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, "Build32-Setup-*.txt")
	if e != nil {
		return e
	}
	_, e = f.WriteString("\ufeff" + log.String())
	if err := f.Close(); e != nil || err != nil {
		return errors.Join(e, err)
	}
	system, err := windows.GetSystemDirectory()
	if err == nil {
		err = exec.Command(filepath.Join(system, "notepad.exe"), f.Name()).Start()
	}
	if err != nil {
		alert("Отчёт сохранён в "+f.Name(), windows.MB_OK)
	}
	return nil
}
func main() {
	if e := run(); e != nil {
		alert("Не удалось завершить проверку. "+e.Error(), windows.MB_ICONERROR)
	}
}
