package main

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Private WinRT ABI used by Windows volume mixer clients. Only the known
// 21H2+ IID is supported. Do not try adjacent slots on unfamiliar builds.
// https://github.com/File-New-Project/EarTrumpet/blob/master/EarTrumpet/Interop/MMDeviceAPI/IAudioPolicyConfigFactoryVariantFor21H2.cs
var (
	combasePolicy    = windows.NewLazySystemDLL("combase.dll")
	initRo           = combasePolicy.NewProc("RoInitialize")
	endRo            = combasePolicy.NewProc("RoUninitialize")
	factoryRo        = combasePolicy.NewProc("RoGetActivationFactory")
	makeHString      = combasePolicy.NewProc("WindowsCreateString")
	getHString       = combasePolicy.NewProc("WindowsGetStringRawBuffer")
	dropHString      = combasePolicy.NewProc("WindowsDeleteString")
	copyPolicyString = windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlMoveMemory")
)

type policyABI struct {
	inspectable        [6]uintptr
	unused             [19]uintptr
	setInput, getInput uintptr
}
type policyInstance struct{ vt *policyABI }
type winPolicy struct {
	factory *policyInstance
	pid     uint32
	process windows.Handle
}

const policyUnsupported uint32 = 0x80004002
const policyGone uint32 = 0x80070490
const captureFlow = 1

func newPolicyString(s string) (uintptr, uint32) {
	if s == "" {
		return 0, 0
	}
	units, e := windows.UTF16FromString(s)
	if e != nil {
		return 0, policyUnsupported
	}
	var h uintptr
	hr, _, _ := makeHString.Call(uintptr(unsafe.Pointer(&units[0])), uintptr(len(units)-1), uintptr(unsafe.Pointer(&h)))
	runtime.KeepAlive(units)
	if uint32(hr) == 0 && h == 0 {
		return 0, policyUnsupported
	}
	return h, uint32(hr)
}

// The process is already pinned and checked against Steam's Dota installation.
// Never act on a newly reused PID, or use a global preference as fallback.
func (p winPolicy) alive() bool {
	state, e := windows.WaitForSingleObject(p.process, 0)
	return e == nil && state == uint32(windows.WAIT_TIMEOUT)
}
func (p winPolicy) read(role int) (string, uint32) {
	if role < 0 || role > 1 || !p.alive() {
		return "", policyGone
	}
	var h uintptr
	hr, _, _ := syscall.SyscallN(p.factory.vt.getInput, uintptr(unsafe.Pointer(p.factory)), uintptr(p.pid), captureFlow, uintptr(role), uintptr(unsafe.Pointer(&h)))
	if h != 0 {
		defer dropHString.Call(h)
	}
	if uint32(hr) != 0 || h == 0 {
		return "", uint32(hr)
	}
	return policyStringValue(h)
}

// The caller owns h for the entire copy. Keep the borrowed native address
// out of Go's pointer graph and validate the explicit UTF-16 length.
func policyStringValue(h uintptr) (string, uint32) {
	var n uint32
	ptr, _, _ := getHString.Call(h, uintptr(unsafe.Pointer(&n)))
	if n == 0 {
		return "", 0
	}
	if ptr == 0 || n > 1024 {
		return "", policyUnsupported
	}
	raw := make([]uint16, n)
	copyPolicyString.Call(uintptr(unsafe.Pointer(&raw[0])), ptr, uintptr(n)*unsafe.Sizeof(raw[0]))
	runtime.KeepAlive(raw)
	for _, v := range raw {
		if v == 0 {
			return "", policyUnsupported
		}
	}
	return windows.UTF16ToString(raw), 0
}
func (p winPolicy) set(role int, target string) uint32 {
	h, code := newPolicyString(target)
	if code != 0 {
		return code
	}
	if h != 0 {
		defer dropHString.Call(h)
	}
	if role < 0 || role > 1 || !p.alive() {
		return policyGone
	}
	hr, _, _ := syscall.SyscallN(p.factory.vt.setInput, uintptr(unsafe.Pointer(p.factory)), uintptr(p.pid), captureFlow, uintptr(role), h)
	return uint32(hr)
}

func (p winPolicy) run(f func(appPolicy)) uint32 {
	for _, proc := range []*windows.LazyProc{initRo, endRo, factoryRo, makeHString, getHString, dropHString, copyPolicyString} {
		if proc.Find() != nil {
			return policyUnsupported
		}
	}
	// main() locks this worker goroutine to a fresh OS thread.
	hr, _, _ := initRo.Call(1)
	if int32(hr) < 0 {
		return uint32(hr)
	}
	defer endRo.Call()
	name, code := newPolicyString("Windows.Media.Internal.AudioPolicyConfig")
	if code != 0 {
		return code
	}
	defer dropHString.Call(name)
	iid, e := windows.GUIDFromString("{ab3d4648-e242-459f-b02f-541c70306324}")
	if e != nil {
		return policyUnsupported
	}
	var factory *policyInstance
	hr, _, _ = factoryRo.Call(name, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory)))
	if uint32(hr) != 0 {
		return uint32(hr)
	}
	if factory == nil || factory.vt == nil || factory.vt.inspectable[2] == 0 {
		return policyUnsupported
	}
	defer syscall.SyscallN(factory.vt.inspectable[2], uintptr(unsafe.Pointer(factory)))
	if factory.vt.setInput == 0 || factory.vt.getInput == 0 {
		return policyUnsupported
	}
	p.factory = factory
	f(p)
	return 0
}
