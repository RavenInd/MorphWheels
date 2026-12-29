package main

import (
	"fmt"
	"golang.org/x/sys/windows"
	"runtime"
	"unsafe"
)

// Windows takes ownership of the movable allocation after SetClipboardData.
// The previous contents are never read or logged.
func writePhrase(hwnd uintptr, label string, eligible func() bool) error {
	s, err := windows.UTF16FromString(label)
	if err != nil || len(s) < 2 {
		return fmt.Errorf("invalid text")
	}
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	n := uintptr(2 * len(s))
	h, _, _ := kernel.NewProc("GlobalAlloc").Call(0x2, n)
	if h == 0 {
		return fmt.Errorf("GlobalAlloc")
	}
	defer func() {
		if h != 0 {
			kernel.NewProc("GlobalFree").Call(h)
		}
	}()
	ptr, _, _ := kernel.NewProc("GlobalLock").Call(h)
	if ptr == 0 {
		return fmt.Errorf("GlobalLock")
	}
	windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlMoveMemory").Call(ptr, uintptr(unsafe.Pointer(&s[0])), n)
	runtime.KeepAlive(s)
	kernel.NewProc("GlobalUnlock").Call(h)
	if !eligible() {
		return fmt.Errorf("focus changed")
	}
	if user("OpenClipboard", hwnd) == 0 {
		return fmt.Errorf("clipboard busy")
	}
	defer user("CloseClipboard")
	if !eligible() || user("EmptyClipboard") == 0 {
		return fmt.Errorf("clipboard unavailable")
	}
	if user("SetClipboardData", 13, h) == 0 {
		return fmt.Errorf("SetClipboardData")
	}
	h = 0
	return nil
}
