package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
)

// A single writer across setup and the client. The usual "is it online?"
// check alone leaves a window for autostart between reading and renaming.
func installedLibrary(remove bool) error {
	root, e := os.UserConfigDir()
	if e != nil {
		return e
	}
	file := filepath.Join(root, "GachiDuo", "library.json")
	ln, e := net.Listen("tcp4", "127.0.0.1:47381")
	if e != nil {
		return errors.New("Закрой MorphWheels и повтори установку или удаление")
	}
	defer ln.Close()
	if e = serviceLibrary(file, remove); e != nil {
		return fmt.Errorf("Не удалось обновить библиотеку. Личные паки сохранены. %w", e)
	}
	return nil
}

// Keep the two generations independent. In particular a user pack present
// only in .bak must never be lost to a copy of the current generation.
func serviceLibrary(file string, remove bool) error {
	for _, path := range []string{file, file + ".bak"} {
		st, e := os.Lstat(path)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		if !st.Mode().IsRegular() {
			return errors.New("Неизвестный тип файла библиотеки")
		}
		old, e := loadLibrary(path)
		if e != nil {
			// Keep unreadable historical backups intact for recovery.
			if path != file {
				continue
			}
			return e
		}
		var next Library
		if remove {
			if old.lib.fromSlots && old.lib.StockVersion == 0 {
				continue
			}
			next, e = personalOnly(old.lib)
		} else {
			if old.lib.StockVersion == stockVersion && !old.lib.retiredStock {
				continue
			}
			updated, err := upgradeStock(old)
			if err != nil {
				return err
			}
			next, e = compactLibrary(updated.lib)
		}
		if e != nil {
			return e
		}
		if remove {
			next.Revision++
		}
		// Keep a recoverable second copy of the personal data on first upgrade.
		// Existing backups are migrated separately, never replaced with the main library.
		if !remove && path == file {
			if _, err := os.Lstat(file + ".bak"); os.IsNotExist(err) {
				if err = atomicWrite(file+".bak", func(f *os.File) error { return writeLibraryJSON(f, next) }); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}
		// A validated temporary file is flushed before replacing a generation.
		// If interrupted between files, running setup again completes the other.
		if e = atomicWrite(path, func(f *os.File) error { return writeLibraryJSON(f, next) }); e != nil {
			return e
		}
	}
	return nil
}

func personalOnly(l Library) (Library, error) {
	old, e := identifyLegacy(l)
	if e != nil {
		return Library{}, e
	}
	next := old
	next.Packs = []Profile{}
	next.Active = 0
	next.Stock = nil
	next.hidden = nil
	next.Version = diskVersion
	next.StockVersion = 0
	next.RolePackNames = true
	for i, p := range old.Packs {
		if p.StockID != "" {
			continue
		}
		if old.Active == i {
			next.Active = len(next.Packs)
		}
		next.Packs = append(next.Packs, p)
	}
	return next, nil
}
