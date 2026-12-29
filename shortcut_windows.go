package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Create a per-user shortcut using IShellLinkW and IPersistFile. The icon
// comes from our executable; Steam's game command is left independent.
func writeShortcut(file, target, args string) error {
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
	for _, v := range []struct {
		index int
		value string
	}{{20, target}, {9, filepath.Dir(target)}, {11, args}} {
		hr, _, _ = syscall.SyscallN(link.vt[v.index], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(wide(v.value))))
		if e := check(hr); e != nil {
			return e
		}
	}
	hr, _, _ = syscall.SyscallN(link.vt[17], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(wide(target))), 0)
	if e := check(hr); e != nil {
		return e
	}
	hr, _, _ = syscall.SyscallN(link.vt[0], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&persist)), uintptr(unsafe.Pointer(&saver)))
	if e := check(hr); e != nil {
		return e
	}
	defer syscall.SyscallN(saver.vt[2], uintptr(unsafe.Pointer(saver)))
	hr, _, _ = syscall.SyscallN(saver.vt[6], uintptr(unsafe.Pointer(saver)), uintptr(unsafe.Pointer(wide(file))), 1)
	return check(hr)
}
