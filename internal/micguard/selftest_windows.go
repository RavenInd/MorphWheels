package micguard

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
)

// SelfTest tests sharing semantics on an inert private scratch file, never
// on an installed helper. Return only stage names for a shareable report.
func SelfTest() (result error) {
	root, err := os.MkdirTemp("", "mw-check-")
	if err != nil {
		return errors.New("temp")
	}
	defer func() {
		if err := os.RemoveAll(root); err != nil && result == nil {
			result = errors.New("cleanup")
		}
	}()
	dir := filepath.Join(root, "Модуль")
	file := filepath.Join(dir, "fixture.bin")
	data := []byte("MorphWheels guard test")
	if os.Mkdir(dir, 0700) != nil || os.WriteFile(file, data, 0600) != nil {
		return errors.New("fixture")
	}
	sum := sha256.Sum256(data)
	pin := hex.EncodeToString(sum[:])
	wrong := sha256.Sum256(nil)
	if g, err := Lock(file, hex.EncodeToString(wrong[:])); err == nil {
		g.Close()
		return errors.New("pin")
	}
	writer, err := os.OpenFile(file, os.O_WRONLY, 0)
	if err != nil {
		return errors.New("open")
	}
	g, err := Lock(file, pin)
	writer.Close()
	if err == nil {
		g.Close()
		return errors.New("writer")
	}
	g, err = Lock(file, pin)
	if err != nil {
		return errors.New("lock")
	}
	defer g.Close()
	if _, err := os.ReadFile(g.Path()); err != nil {
		return errors.New("read")
	}
	if w, e := os.OpenFile(file, os.O_WRONLY, 0); e == nil {
		w.Close()
		return errors.New("write")
	}
	if os.Rename(file, file+".old") == nil {
		return errors.New("rename-file")
	}
	if os.Rename(dir, dir+".old") == nil {
		return errors.New("rename-dir")
	}
	g.Close()
	if os.Rename(file, file+".old") != nil || os.Rename(dir, dir+".old") != nil {
		return errors.New("release")
	}
	return nil
}
