package main

import (
	"errors"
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

// The installer only blocks new launches until the finish page. It sends
// the exit request separately, after validating the installed payload.
const updateName = "Local\\MorphWheels.Updating." + version

func beginClientShutdown() (func(), error) {
	h, err := windows.CreateMutex(nil, false, wide(removalName))
	if h == 0 || (err != nil && err != windows.ERROR_ALREADY_EXISTS) {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return nil, errors.New("Не удалось запросить завершение MorphWheels")
	}
	return func() { windows.CloseHandle(h) }, nil
}
func removalPending() bool { return mutexPresent(removalName) }
func launchBlocked() bool  { return removalPending() || mutexPresent(updateName) }
func mutexPresent(name string) bool {
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, wide(name))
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

func removingInstalledClient() bool { return installedClient() && launchBlocked() }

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

// Snapshot before creating the D13 shutdown signal. Closing the editor
// destroys its window while the hidden overlay continues to run in the tray.
const overlayClass = "MorphWheelsWheelLab"
const editorClass = "MorphWheels.Studio.0191"

func installedLaunchMode(plan updatePlan, dest string) updateLaunch {
	if !plan.installed {
		return freshInstall
	}
	present := func(windows.HWND) bool { return true }
	editor := visitInstalledWindow(editorClass, filepath.Join(dest, "MorphWheelsClient.exe"), present)
	overlay := visitInstalledWindow(overlayClass, filepath.Join(dest, "MorphWheels.exe"), present)
	online := (editor || overlay) && isStudioOnline()
	return plan.launchMode(online, editor, overlay)
}

// Only D11/D12 need WM_CLOSE. Keep the owner handle open during dispatch.
func closeLegacyWindow(exe string) {
	visitInstalledWindow(overlayClass, exe, func(hwnd windows.HWND) bool {
		return user("PostMessageW", uintptr(hwnd), 0x10, 0, 0) != 0 // WM_CLOSE -> requestExit(false)
	})
}

func visitInstalledWindow(class, exe string, visit func(windows.HWND) bool) bool {
	className := wide(class)
	var after uintptr
	for i := 0; i < 64; i++ {
		w, _, _ := userProcedure("FindWindowExW").Call(0, after, uintptr(unsafe.Pointer(className)), 0)
		if w == 0 || w == after {
			return false
		}
		after = w
		if withVerifiedOwner(windows.HWND(w), exe, visit) {
			return true
		}
	}
	return false
}

func withVerifiedOwner(hwnd windows.HWND, exe string, visit func(windows.HWND) bool) bool {
	var pid, again uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid == 0 || pid == uint32(os.Getpid()) {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var path [32768]uint16
	n := uint32(len(path))
	if windows.QueryFullProcessImageName(h, 0, &path[0], &n) != nil || !strings.EqualFold(windows.UTF16ToString(path[:n]), exe) {
		return false
	}
	if _, err = windows.GetWindowThreadProcessId(hwnd, &again); err != nil || pid != again {
		return false
	}
	return visit(hwnd)
}
