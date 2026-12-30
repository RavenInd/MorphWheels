package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The confirmed NSIS uninstall holds the same handle until deletion ends.
// Its lifetime is the signal, including when either process exits abnormally.
const removalName = "Local\\MorphWheels.Removing." + version

func removalPending() bool {
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, wide(removalName))
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}
func installedClient() bool {
	exe, err := os.Executable()
	local := os.Getenv("LOCALAPPDATA")
	return err == nil && filepath.IsAbs(local) && strings.EqualFold(exe, installedLauncher())
}

func removingInstalledClient() bool { return installedClient() && removalPending() }

// Request the ordinary tray exit, including PTT release and voice cleanup.
// A configuration dialog can temporarily veto the request. Retry on the next tick.
func (s *Studio) removalProbe() (uint32, bool) {
	pid, known := dotaProcess()
	s.exitForRemoval(pid, known, removalPending())
	return pid, known
}

// Never terminate by name. Before disabling startup the watcher still lives
// in MorphWheels.exe, so use the studio listener for that first phase.
func removalIdle(dest string, includeWatcher bool) bool {
	if isStudioOnline() {
		return false
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for err = windows.Process32First(snap, &p); err == nil; err = windows.Process32Next(snap, &p) {
		if p.ProcessID == uint32(os.Getpid()) {
			continue
		}
		name := windows.UTF16ToString(p.ExeFile[:])
		if !strings.EqualFold(name, "MorphWheelsClient.exe") && !strings.EqualFold(name, "MorphSession.exe") &&
			!strings.EqualFold(name, "MorphAudioSend.exe") && !(includeWatcher && strings.EqualFold(name, "MorphWheels.exe")) {
			continue
		}
		h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.ProcessID)
		if e != nil {
			return false
		}
		var path [32768]uint16
		n := uint32(len(path))
		e = windows.QueryFullProcessImageName(h, 0, &path[0], &n)
		windows.CloseHandle(h)
		if e != nil || strings.EqualFold(filepath.Dir(windows.UTF16ToString(path[:n])), dest) {
			return false
		}
	}
	return err == windows.ERROR_NO_MORE_FILES
}
func awaitRemovalIdle(dest string, includeWatcher bool) error {
	return waitForExit(func() bool { return removalIdle(dest, includeWatcher) }, 15*time.Second, 150*time.Millisecond)
}
