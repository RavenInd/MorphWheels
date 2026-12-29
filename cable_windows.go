package main

import (
	"fmt"
	"github.com/gen2brain/wasapi"
	"golang.org/x/sys/windows"

	"runtime"
	"unsafe"
)

func verifyInstaller(exe string) error {
	f := windows.WinTrustFileInfo{FilePath: wide(exe)}
	f.Size = uint32(unsafe.Sizeof(f))
	data := windows.WinTrustData{UIChoice: windows.WTD_UI_NONE, UnionChoice: windows.WTD_CHOICE_FILE,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&f), StateAction: windows.WTD_STATEACTION_VERIFY,
		ProvFlags: windows.WTD_REVOCATION_CHECK_CHAIN_EXCLUDE_ROOT | windows.WTD_DISABLE_MD2_MD4}
	data.Size = uint32(unsafe.Sizeof(data))
	action := windows.WINTRUST_ACTION_GENERIC_VERIFY_V2
	e := windows.WinVerifyTrustEx(^windows.HWND(0), &action, &data)
	data.StateAction = windows.WTD_STATEACTION_CLOSE
	windows.WinVerifyTrustEx(^windows.HWND(0), &action, &data)
	runtime.KeepAlive(f)
	if e != nil {
		return fmt.Errorf("Windows не подтвердила подпись установщика · %w", e)
	}
	return nil
}

func systemUsesCable() bool {
	for _, role := range []wasapi.Role{wasapi.Multimedia, wasapi.Console, wasapi.Communications} {
		if d, e := wasapi.DefaultDevice(wasapi.Render, role); e == nil && isCableSink(d.Name) {
			return true
		}
	}
	return false
}
func openSoundSettings() error {
	return windows.ShellExecute(0, wide("open"), wide("ms-settings:sound"), nil, nil, 1)
}
