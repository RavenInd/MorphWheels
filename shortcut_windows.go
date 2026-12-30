package main

import (
	"fmt"
	"golang.org/x/sys/windows/registry"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Create a per-user shortcut using IShellLinkW and IPersistFile. The icon
// comes from our executable; Steam's game command is left independent.
func manageShortcut(file, target, args string, remove bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, 2); err != nil && err != syscall.Errno(1) {
		return err
	}
	defer windows.CoUninitialize()
	cls, _ := windows.GUIDFromString("{00021401-0000-0000-C000-000000000046}")
	iid, _ := windows.GUIDFromString("{000214F9-0000-0000-C000-000000000046}")
	persist, _ := windows.GUIDFromString("{0000010b-0000-0000-C000-000000000046}")
	type object struct{ vt *[21]uintptr }
	var link, saver *object
	check := func(hr uintptr) error {
		if int32(hr) < 0 {
			return fmt.Errorf("Shell link HRESULT 0x%08x", uint32(hr))
		}
		return nil
	}
	create := windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	hr, _, _ := create.Call(uintptr(unsafe.Pointer(&cls)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&link)))
	if e := check(hr); e != nil {
		return e
	}
	defer syscall.SyscallN(link.vt[2], uintptr(unsafe.Pointer(link)))
	hr, _, _ = syscall.SyscallN(link.vt[0], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&persist)), uintptr(unsafe.Pointer(&saver)))
	if e := check(hr); e != nil {
		return e
	}
	defer syscall.SyscallN(saver.vt[2], uintptr(unsafe.Pointer(saver)))
	// Check the actual path AND arguments before changing an existing .lnk.
	if st, err := os.Lstat(file); err == nil {
		if !st.Mode().IsRegular() {
			return nil
		}
		hr, _, _ = syscall.SyscallN(saver.vt[5], uintptr(unsafe.Pointer(saver)), uintptr(unsafe.Pointer(wide(file))), 0)
		if hr != 0 {
			return nil
		}
		var pathBuf, argBuf [32768]uint16
		hr, _, _ = syscall.SyscallN(link.vt[3], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&pathBuf[0])), uintptr(len(pathBuf)), 0, 4)
		if hr != 0 {
			return nil
		}
		hr, _, _ = syscall.SyscallN(link.vt[10], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&argBuf[0])), uintptr(len(argBuf)))
		matches := ownShortcut
		if remove {
			matches = removableShortcut
		}
		if hr != 0 || !matches(target, args, windows.UTF16ToString(pathBuf[:]), windows.UTF16ToString(argBuf[:])) {
			return nil
		}
		if remove {
			return os.Remove(file)
		}
	} else if !os.IsNotExist(err) {
		return err
	} else if remove {
		return nil
	}
	for _, v := range []struct {
		index int
		value string
	}{{20, target}, {9, filepath.Dir(target)}, {11, args}} {
		hr, _, _ = syscall.SyscallN(link.vt[v.index], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(wide(v.value))))
		if e := check(hr); e != nil {
			return e
		}
	}
	// IShellLink::SetIconLocation uses a negative index for a resource ID.
	// Name the MW group explicitly so old path/index-0 thumbnails are not reused.
	iconIndex := int32(-101)
	hr, _, _ = syscall.SyscallN(link.vt[17], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(wide(target))), uintptr(iconIndex))
	if e := check(hr); e != nil {
		return e
	}
	hr, _, _ = syscall.SyscallN(saver.vt[6], uintptr(unsafe.Pointer(saver)), uintptr(unsafe.Pointer(wide(file))), 1)
	if err := check(hr); err != nil {
		return err
	}
	// SHCNE_UPDATEITEM | SHCNF_PATHW, only for this owned, saved shortcut.
	windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify").Call(0x2000, 5, uintptr(unsafe.Pointer(wide(file))), 0)
	return nil
}

func desktopShortcut(target string, create, remove bool) error {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil {
		return err
	}
	file := filepath.Join(dir, "MorphWheels.lnk")
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall\MorphWheels`, registry.QUERY_VALUE|registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer k.Close()
	prior, _, _ := k.GetStringValue("DesktopShortcut")
	if _, err = os.Lstat(file); err == nil {
		if !strings.EqualFold(prior, file) {
			return nil
		}
	} else if !os.IsNotExist(err) {
		return err
	} else if !create || remove {
		return nil
	}
	if err = manageShortcut(file, target, "", remove); err != nil {
		return err
	}
	if !remove {
		return k.SetStringValue("DesktopShortcut", file)
	}
	return nil
}
