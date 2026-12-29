package main

import (
	"context"
	"errors"
	"example.com/gachiduo/internal/audio"
	"example.com/gachiduo/internal/dotakeys"
	"github.com/gen2brain/wasapi"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

// Follow the endpoint devnode to its audio interface; never substitute a
// different microphone by matching a partial friendly name.
func hardwareID(id string) string {
	if !captureID.MatchString(id) {
		return ""
	}
	lib := windows.NewLazySystemDLL("cfgmgr32.dll")
	var n uint32
	rc, _, _ := lib.NewProc("CM_Locate_DevNodeW").Call(uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(wide(`SWD\MMDEVAPI\`+id))), 0)
	for i := 0; rc == 0 && i < 6; i++ {
		var buf [4096]uint16
		size := uint32(unsafe.Sizeof(buf))
		var typ uint32
		r, _, _ := lib.NewProc("CM_Get_DevNode_Registry_PropertyW").Call(uintptr(n), 2, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0)
		if r == 0 && typ == windows.REG_MULTI_SZ {
			hw := strings.ToUpper(windows.UTF16ToString(buf[:]))
			for _, pre := range []string{`USB\VID_`, `HDAUDIO\`, `INTELAUDIO\`, `BTHHFENUM\`, `BTHENUM\`} {
				if strings.HasPrefix(hw, pre) {
					return hw
				}
			}
		}
		rc, _, _ = lib.NewProc("CM_Get_Parent").Call(uintptr(unsafe.Pointer(&n)), uintptr(n), 0)
	}
	return ""
}
func captureSessions(ctx context.Context) []string {
	pid, known := dotaProcess()
	if !known || pid == 0 {
		return nil
	}
	path, e := voiceTool("MorphAudioSend.exe")
	if e != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 1100*time.Millisecond)
	defer cancel()
	out, e := exec.CommandContext(ctx, path, "--probe", strconv.FormatUint(uint64(pid), 10)).Output()
	if e != nil {
		return nil
	}
	return strings.Fields(string(out))
}
func endpointChoice(selected string) (audio.Endpoint, string, error) {
	dev, e := audio.List()
	if e != nil {
		return audio.Endpoint{}, "", e
	}
	active := captureSessions(context.Background())
	var config, system string
	if dir, _, err := dotakeys.LocalConfig(); err == nil {
		if v, err := findVoice(dir); err == nil {
			config = v.previous
		}
	}
	if config == "" || config == "#OS_Default_Device" {
		if d, err := wasapi.DefaultDevice(wasapi.Capture, wasapi.Communications); err == nil {
			system = d.ID
		}
	}
	return resolveCapture(dev, config, system, selected, active)
}
func endpointGUID(id string) string {
	if !captureID.MatchString(id) {
		return ""
	}
	return strings.ToUpper(id[strings.LastIndexByte(id, '{'):])
}
func authorized(guid string) bool {
	if guid == "" {
		return false
	}
	key, e := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\MorphAudio\Capture`, registry.QUERY_VALUE)
	if e != nil {
		return false
	}
	defer key.Close()
	value, _, e := key.GetStringValue(guid)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	return e == nil && err == nil && user.User.Sid.String() == value
}
func directStatus(selected string) directInfo {
	d, source, e := endpointChoice(selected)
	if e != nil {
		return directInfo{Detail: e.Error()}
	}
	result := directInfo{Name: d.Name + " · " + source, ID: d.ID, Hardware: hardwareID(d.ID)}
	result.ProfileMatch = matchingAudioProfile(result.Hardware)
	result.PackageStaged = audioPackagePin != ""
	guid := endpointGUID(d.ID)
	if !authorized(guid) {
		result.Detail = "Для этого входа нет разрешённого пакета APO. Микрофон и настройки Dota не изменены."
		return result
	}
	result.Authorized = true
	handle, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("OpenFileMappingW").Call(6, 0, uintptr(unsafe.Pointer(wide(`Global\MorphAudio.Mic.1.`+guid))))
	if handle == 0 {
		result.Detail = "Канал APO пока не активен. Проверь его при открытом голосовом чате."
		return result
	}
	windows.CloseHandle(windows.Handle(handle))
	result.Ready = true
	result.Detail = "Канал APO открыт. Передачу проверь в лобби."
	return result
}
func prepareDirect(o Preferences, _ string) (func(context.Context, audio.Route, []byte) error, error) {
	d, _, e := endpointChoice(o.CaptureID)
	if e != nil {
		return nil, e
	}
	guid := endpointGUID(d.ID)
	if !authorized(guid) {
		return nil, errors.New("Для этого входа не подключён APO. Клип отменён")
	}
	path, e := voiceTool("MorphAudioSend.exe")
	if e != nil {
		return nil, e
	}
	return func(ctx context.Context, _ audio.Route, pcm []byte) error {
		// Recheck after PTT. Never publish to an endpoint inferred from settings alone.
		if !awaitCapture(ctx, d.ID, captureSessions, 75*time.Millisecond) {
			return errors.New("Не подтверждён активный вход Dota. Клип отменён")
		}
		pid, known := dotaProcess()
		if !known || pid == 0 || !authorized(guid) {
			return errors.New("Сеанс голосового чата недоступен")
		}
		return voiceSend(ctx, path, []string{guid, strconv.FormatUint(uint64(pid), 10)}, pcm)
	}, nil
}

func defaultPipeWire() bool { return false }
