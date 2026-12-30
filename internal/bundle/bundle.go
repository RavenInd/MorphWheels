// Package bundle verifies the ordered Windows payload. It does not change
// installed files or decide whether an upgrade is allowed.
package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Files returns a new slice. Its order is part of the on-disk protocol.
func Files() []string {
	return []string{"MorphWheels.exe", "MorphWheelsClient.exe", "MorphSession.exe", "MorphAudioSend.exe", "MorphAudioCapture.dll", "README.md", "THIRD_PARTY_NOTICES.txt"}
}

// Hash a bounded stream. Do not follow symlinks or accept a changed file.
func Hash(path string) ([32]byte, error) {
	var result [32]byte
	st, e := os.Lstat(path)
	if e != nil {
		return result, e
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 32<<20 {
		return result, fmt.Errorf("invalid bundle file: %s", filepath.Base(path))
	}
	f, e := os.Open(path)
	if e != nil {
		return result, e
	}
	defer f.Close()
	return HashOpen(f, st)
}

// Hash the open handle itself. Windows also uses this while holding the
// launch guard, so validation and process creation refer to the same file.
func HashOpen(f *os.File, st os.FileInfo) ([32]byte, error) {
	var result [32]byte
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 32<<20 {
		return result, fmt.Errorf("invalid bundle file")
	}
	opened, e := f.Stat()
	if e != nil || !os.SameFile(st, opened) {
		return result, fmt.Errorf("bundle file changed")
	}
	hash := sha256.New()
	n, e := io.Copy(hash, io.LimitReader(f, st.Size()+1))
	if e != nil || n != st.Size() {
		return result, fmt.Errorf("bundle read failed")
	}
	copy(result[:], hash.Sum(nil))
	return result, nil
}

// Scan counts present files even for partial removals. It never emits a
// digest for an incomplete set. resolve maps a name to an installed or
// staging path. The third result identifies the file on read failure.
func Scan(resolve func(string) string) (digest string, count int, failed string, err error) {
	files := Files()
	h := sha256.New()
	for _, name := range files {
		path := resolve(name)
		sum, e := Hash(path)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return "", count, name, e
		}
		h.Write(sum[:])
		count++
	}
	if count != len(files) {
		return "", count, "", nil
	}
	return hex.EncodeToString(h.Sum(nil)), count, "", nil
}

// Digest requires the complete set. Missing files must remain distinguishable
// from unreadable files when planning an interrupted uninstall.
func Digest(resolve func(string) string) (string, error) {
	sum, _, _, err := Scan(resolve)
	if err == nil && sum == "" {
		err = os.ErrNotExist
	}
	return sum, err
}
