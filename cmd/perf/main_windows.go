package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	open = 0
	mini = 1
	tray = 2
)

var phases = []string{"Окно открыто", "Окно свёрнуто", "Только трей"}
var user = windows.NewLazySystemDLL("user32.dll")
var find = user.NewProc("FindWindowW")
var minimized = user.NewProc("IsIconic")
var visible = user.NewProc("IsWindowVisible")
var memInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

func ptr(s string) *uint16 { x, _ := windows.UTF16PtrFromString(s); return x }
func alert(text string, choice bool) bool {
	flags := uint32(0x10040)
	if choice {
		flags |= 1
	}
	result, e := windows.MessageBox(0, ptr(text), ptr("MorphWheels · D21 Perf"), flags)
	return e == nil && result == 1
}
func window(class string) uintptr {
	h, _, _ := find.Call(0, uintptr(unsafe.Pointer(ptr(class))))
	return h
}
func phase() int {
	if window("MorphWheelsWheelLab") == 0 {
		return -1
	}
	h := window("MorphWheels.Studio.0191")
	if h == 0 {
		return tray
	}
	if v, _, _ := minimized.Call(h); v != 0 {
		return mini
	}
	if v, _, _ := visible.Call(h); v != 0 {
		return open
	}
	return -1
}
func ticks(v windows.Filetime) uint64 { return uint64(v.HighDateTime)<<32 | uint64(v.LowDateTime) }
func inspect(p process) (id, sample, error) {
	h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.pid)
	if e != nil {
		return id{}, sample{}, e
	}
	defer windows.CloseHandle(h)
	var born, exit, k, u windows.Filetime
	if err := windows.GetProcessTimes(h, &born, &exit, &k, &u); err != nil {
		return id{}, sample{}, err
	}
	var m struct {
		Size, Faults                                 uint32
		Peak, RSS, PP, P, PN, N, PF, PeakPF, Private uintptr
	}
	m.Size = uint32(unsafe.Sizeof(m))
	if ok, _, err := memInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.Size)); ok == 0 {
		return id{}, sample{}, err
	}
	return id{p.pid, ticks(born)}, sample{p.group, ticks(k) + ticks(u), float64(m.RSS) / (1 << 20), float64(m.Private) / (1 << 20)}, nil
}

type probe struct {
	session uint32
	tracked map[uint32]uint64
}

func (q *probe) read() (frame, error) {
	f := frame{at: time.Now(), tasks: map[id]sample{}}
	snap, e := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if e != nil {
		return f, e
	}
	defer windows.CloseHandle(snap)
	var v windows.ProcessEntry32
	v.Size = uint32(unsafe.Sizeof(v))
	ps := map[uint32]process{}
	for e = windows.Process32First(snap, &v); e == nil; e = windows.Process32Next(snap, &v) {
		var g int
		switch strings.ToLower(windows.UTF16ToString(v.ExeFile[:])) {
		case "morphwheels.exe":
			g = engine
		case "morphsession.exe":
			g = mic
		case "morphwheelsclient.exe":
			g = editor
		case "msedgewebview2.exe":
			g = web
		default:
			continue
		}
		var sid uint32
		if windows.ProcessIdToSessionId(v.ProcessID, &sid) != nil || sid != q.session {
			continue
		}
		ps[v.ProcessID] = process{v.ProcessID, v.ParentProcessID, g}
	}
	if e != windows.ERROR_NO_MORE_FILES {
		return f, e
	}
	// Invalidate stale browser identities before following their descendants.
	seen := map[uint32]uint64{}
	for pid, born := range q.tracked {
		if p, ok := ps[pid]; ok && p.group == web {
			key, _, err := inspect(p)
			if err == nil && key.born == born {
				seen[pid] = born
			}
		}
	}
	q.tracked = map[uint32]uint64{}
	for _, p := range ps {
		if p.group == web && !belongs(p, ps, seen) {
			continue
		}
		key, row, e := inspect(p)
		if e != nil {
			f.errors++
			continue
		}
		f.tasks[key] = row
		if p.group == web {
			q.tracked[key.pid] = key.born
		}
	}
	return f, nil
}
func measure(q *probe, want int) (series, error) {
	end := time.Now().Add(2 * time.Minute)
	var s series
	var last frame
	var since time.Time
	for time.Now().Before(end) {
		if phase() != want {
			since = time.Time{}
			s = series{}
			last = frame{}
			time.Sleep(400 * time.Millisecond)
			continue
		}
		if since.IsZero() {
			since = time.Now()
		}
		f, e := q.read()
		if e != nil {
			return s, e
		}
		if time.Since(since) >= 7*time.Second {
			if last.at.IsZero() {
				s.errors += f.errors
			} else {
				s.add(last, f, runtime.NumCPU())
			}
			last = f
			if s.n >= 20 && phase() == want {
				if s.rows[engine].count == 0 || want != tray && s.rows[editor].count == 0 {
					return s, fmt.Errorf("Нет данных основного процесса")
				}
				return s, nil
			}
		}
		time.Sleep(time.Second)
	}
	return s, fmt.Errorf("Не удалось дождаться состояния «%s» на 27 секунд", phases[want])
}
func panelLog() string {
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	path := filepath.Join(d, "MorphWheels", "client.log")
	st, err := os.Stat(path)
	if err != nil || st.Size() > 1<<20 {
		return ""
	}
	data, _ := os.ReadFile(path)
	return string(data)
}
func run() error {
	var q probe
	if e := windows.ProcessIdToSessionId(uint32(os.Getpid()), &q.session); e != nil {
		return e
	}
	var out strings.Builder
	var initialLog string
	fmt.Fprintf(&out, "MorphWheels · D21 Perf · Windows x64 · %d логических процессоров\n", runtime.NumCPU())
	out.WriteString("Процессы | в конце/макс. | CPU ср., % системы | WS ср., МиБ | Private ср./пик, МиБ\n")
	for i, hint := range []string{
		"Открой MorphWheels, оставь главное окно развёрнутым и нажми ОК. Сохрани черновики. Не меняй состояние окна до следующего сообщения.",
		"Сверни окно MorphWheels кнопкой «–», затем нажми ОК. Оставь его свёрнутым.",
		"Разверни MorphWheels и проверь, что колёса видны. Закрой окно крестиком, оставь приложение в трее и нажми ОК. Не выбирай «Завершить».",
	} {
		if !alert(fmt.Sprintf("Шаг %d из 3 · около 27 секунд\n\n%s\n\nИзмеряются ресурсы процессов. Аудио не считывается. Отчёт сохраняется только на этом ПК.", i+1, hint), true) {
			return nil
		}
		s, e := measure(&q, i)
		if e != nil {
			return e
		}
		s.report(&out, phases[i])
		if i == open {
			initialLog = panelLog()
			if strings.HasPrefix(initialLog, "MorphWheels 0.22.0.30\n") {
				fmt.Fprintln(&out, "Версия окна · 0.22.0.30")
			} else if strings.HasPrefix(initialLog, "MorphWheels 0.22.0.28\n") {
				fmt.Fprintln(&out, "Версия окна · 0.22.0.28")
			} else if strings.HasPrefix(initialLog, "MorphWheels 0.22.0.27\n") {
				fmt.Fprintln(&out, "Версия окна · 0.22.0.27")
			} else if strings.HasPrefix(initialLog, "MorphWheels 0.22.0.26\n") {
				fmt.Fprintln(&out, "Версия окна · 0.22.0.26")
			} else if strings.HasPrefix(initialLog, "MorphWheels 0.22.0 D25\n") {
				fmt.Fprintln(&out, "Версия окна · D25")
			} else if strings.HasPrefix(initialLog, "MorphWheels 0.22.0 D24\n") {
				fmt.Fprintln(&out, "Версия окна · D24")
			} else if strings.HasPrefix(initialLog, "MorphWheels 0.22.0 D23\n") {
				fmt.Fprintln(&out, "Версия окна · D23")
			} else if strings.HasPrefix(initialLog, "MorphWheels 0.22.0 D22\n") {
				fmt.Fprintln(&out, "Версия окна · D22")
			} else if strings.HasPrefix(initialLog, "MorphWheels 0.22.0 D21\n") {
				fmt.Fprintln(&out, "Версия окна · D21")
			} else {
				fmt.Fprintln(&out, "Версия окна · отметки D21 нет")
			}
		}
		if i == mini {
			fmt.Fprintln(&out, "Новое событие в client.log ·", suspension(initialLog, panelLog()))
		}
	}
	out.WriteString("\nПосле 7 с ожидания на этапе — 20 интервалов. WS может учитывать общие страницы повторно. Смена процессов и ошибки могут занизить CPU. Показаны только новые отметки WebView2 после этапа с открытым окном.\n")
	home, e := os.UserHomeDir()
	if e != nil {
		return e
	}
	dir := filepath.Join(home, "MorphWheels")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, "D21-Perf-*.txt")
	if e != nil {
		return e
	}
	_, e = f.WriteString("\ufeff" + strings.ReplaceAll(out.String(), "\n", "\r\n"))
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	system, e := windows.GetSystemDirectory()
	if e == nil && exec.Command(filepath.Join(system, "notepad.exe"), f.Name()).Start() == nil {
		return nil
	}
	alert("Отчёт сохранён\n"+f.Name(), false)
	return nil
}
func main() {
	if err := run(); err != nil {
		alert(err.Error(), false)
	}
}
