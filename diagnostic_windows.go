package main

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os/exec"
	"time"
	"unsafe"
)

var (
	statsKernel  = windows.NewLazySystemDLL("kernel32.dll")
	memoryInfo   = statsKernel.NewProc("K32GetProcessMemoryInfo")
	handleCount  = statsKernel.NewProc("GetProcessHandleCount")
	guiResources = windows.NewLazySystemDLL("user32.dll").NewProc("GetGuiResources")
)

func processUsage() usage {
	u := usage{PrivateKiB: -1, GDI: -1, Handles: -1, CPUms: -1, ResidentKiB: -1}
	proc := windows.CurrentProcess()
	var begin, exit, k, user windows.Filetime
	if windows.GetProcessTimes(proc, &begin, &exit, &k, &user) == nil {
		ticks := func(t windows.Filetime) int64 { return int64(t.HighDateTime)<<32 | int64(t.LowDateTime) }
		u.CPUms = (ticks(k) + ticks(user)) / 10000
	}
	var mem struct {
		Size, PageFaults                                                                        uint32
		PeakRSS, RSS, PeakPaged, Paged, PeakNonPaged, NonPaged, PageFile, PeakPageFile, Private uintptr
	}
	mem.Size = uint32(unsafe.Sizeof(mem))
	if ok, _, _ := memoryInfo.Call(uintptr(proc), uintptr(unsafe.Pointer(&mem)), uintptr(mem.Size)); ok != 0 {
		u.ResidentKiB = int64(mem.RSS / 1024)
		u.PrivateKiB = int64(mem.Private / 1024)
	}
	var n uint32
	if ok, _, _ := handleCount.Call(uintptr(proc), uintptr(unsafe.Pointer(&n))); ok != 0 {
		u.Handles = int64(n)
	}
	if g, _, err := guiResources.Call(uintptr(proc), 0); g != 0 || err == windows.ERROR_SUCCESS {
		u.GDI = int64(g)
	}
	return u
}

func offlineVoice() string {
	path, err := voiceTool("MorphAudioSend.exe")
	if err != nil {
		return "missing"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	err = exec.CommandContext(ctx, path, "--offline-test").Run()
	if err == nil {
		return "pass"
	}
	if ctx.Err() != nil {
		return "timeout"
	}
	var ex *exec.ExitError
	if errors.As(err, &ex) {
		return fmt.Sprintf("failed-%d", ex.ExitCode())
	}
	return "unavailable"
}

func installerReadyMS() int64 {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall\MorphWheels`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return -1
	}
	defer k.Close()
	installed, _, err := k.GetStringValue("DisplayVersion")
	if err != nil || installed != version {
		return -1
	}
	ms, typ, err := k.GetIntegerValue("SetupProcessToPageMs")
	if err != nil || typ != registry.DWORD || ms >= 3600000 {
		return -1
	}
	return int64(ms)
}
