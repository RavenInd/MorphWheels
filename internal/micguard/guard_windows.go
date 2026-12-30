// Package micguard pins a Windows helper to its checked file until launch.
// It cannot launch a process, prompt for elevation or change system settings.
package micguard

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"example.com/gachiduo/internal/bundle"
	"golang.org/x/sys/windows"
)

var errRejected = errors.New("helper validation failed")

// Keep both the helper and its immediate directory open until the OS
// accepts the launch (including the UAC prompt). Hash the same open handle.
// This complements the embedded pin, it does not authenticate the parent.
type Guard struct {
	file *os.File
	dir  windows.Handle
}

func (g *Guard) Close() {
	if g.file != nil {
		_ = g.file.Close()
		g.file = nil
	}
	if g.dir != 0 && g.dir != windows.InvalidHandle {
		_ = windows.CloseHandle(g.dir)
		g.dir = 0
	}
}

// Lock returns a guard owned by the caller. Hold it through Start or ShellExecuteEx.
func Lock(path, pin string) (*Guard, error) {
	var guard Guard
	fail := func() (*Guard, error) {
		guard.Close()
		return nil, errRejected
	}
	if !filepath.IsAbs(path) || len(pin) != 64 {
		return fail()
	}
	folder, e := windows.UTF16PtrFromString(filepath.Dir(path))
	if e != nil {
		return fail()
	}
	file, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return fail()
	}
	dir, e := windows.CreateFile(folder, windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return fail()
	}
	guard.dir = dir
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(dir, &info) != nil ||
		info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != windows.FILE_ATTRIBUTE_DIRECTORY {
		return fail()
	}
	h, e := windows.CreateFile(file, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return fail()
	}
	guard.file = os.NewFile(uintptr(h), path)
	if windows.GetFileInformationByHandle(h, &info) != nil || info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		return fail()
	}
	st, e := os.Lstat(path)
	if e != nil {
		return fail()
	}
	hash, e := bundle.HashOpen(guard.file, st)
	if e != nil || hex.EncodeToString(hash[:]) != pin {
		return fail()
	}
	return &guard, nil
}

func (g *Guard) Path() string { return g.file.Name() }
