package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"example.com/gachiduo/internal/audio"
)

// Both disk versions can contain personal base64 WAVs. Decode at most one entry at a time: passing
// the whole library to Decoder.Decode would also buffer the entire input.
var errLibrarySize = errors.New("Библиотека превышает 96 МиБ. Экспортируй и убери лишний пак")

type libraryReader struct {
	*json.Decoder
	strict    bool
	editorIDs bool
	// Only backup verification may discard validated payloads. This tiny
	// canonical sample keeps the sound-vs-text checks in prepareLibrary.
	verifiedSample []byte
}

func (r libraryReader) object(fields map[string]any) error {
	t, err := r.Token()
	if err != nil {
		return err
	}
	if t != json.Delim('{') {
		return errors.New("Ожидался объект библиотеки")
	}
	for r.More() {
		k, e := r.Token()
		if e != nil {
			return e
		}
		key, ok := k.(string)
		if !ok {
			return errors.New("Ошибка чтения библиотеки")
		}
		name := strings.ToLower(key)
		dst := fields[name]
		if r.strict {
			if dst == nil {
				return errors.New("Неизвестное или повторное поле библиотеки")
			}
			delete(fields, name)
		}
		switch dest := dst.(type) {
		case func() error:
			e = dest()
		case nil: // As in json.Unmarshal, tolerate unknown fields in older files.
			var unused json.RawMessage
			e = r.Decode(&unused)
		default:
			e = r.Decode(dest)
		}
		if e != nil {
			return e
		}
	}
	_, err = r.Token()
	return err
}

func readList[T any](r libraryReader, dst *[]T, limit int, read func(*T) error) func() error {
	return func() error {
		t, err := r.Token()
		if err != nil {
			return err
		}
		*dst = nil
		if t == nil {
			return nil
		}
		if t != json.Delim('[') {
			return errors.New("Ожидался список библиотеки")
		}
		*dst = []T{}
		for r.More() {
			if len(*dst) >= limit {
				return errors.New("Превышен лимит элементов библиотеки")
			}
			var v T
			if err := read(&v); err != nil {
				return err
			}
			*dst = append(*dst, v)
		}
		_, err = r.Token()
		return err
	}
}
func (r libraryReader) wheel(w *Ring) error {
	return r.object(map[string]any{
		"name": &w.Name, "kind": &w.Kind, "key": &w.Key, "random": &w.Random, "enabled": &w.Enabled,
		"items": readList(r, &w.Items, 10, func(v *Entry) error {
			if err := r.Decode(v); err != nil {
				return err
			}
			if r.verifiedSample != nil && len(v.Sound) > 0 {
				if !audio.CanonicalWave(v.Sound) {
					return errors.New("Повреждён WAV в библиотеке")
				}
				v.Sound = r.verifiedSample
			}
			return nil
		}),
	})
}
func (r libraryReader) profile(p *Profile) error {
	fields := map[string]any{"name": &p.Name, "wheels": readList(r, &p.Wheels, 32, r.wheel)}
	if !r.strict || r.editorIDs {
		fields["stockid"] = &p.StockID
	}
	return r.object(fields)
}

func (r libraryReader) library(l *Library) error {
	limit := 32
	if r.editorIDs {
		limit = maxProfiles
	}
	fields := map[string]any{
		"version": &l.Version, "revision": &l.Revision, "active": &l.Active,
		"rolepacknames": &l.RolePackNames, "stockversion": &l.StockVersion, "options": &l.Options,
		"packs": readList(r, &l.Packs, limit, r.profile),
	}
	if !r.strict {
		fields["stock"] = readList(r, &l.Stock, 6, func(v *stockSlot) error { return r.Decode(v) })
	}
	return r.object(fields)
}

func endJSON(dec *json.Decoder, err error) error {
	if err != nil {
		return err
	}
	if _, e := dec.Token(); e != io.EOF {
		return errors.New("Лишние данные после JSON")
	}
	return nil
}

func editorReader(src io.Reader) libraryReader {
	r := libraryReader{Decoder: json.NewDecoder(src), strict: true}
	r.DisallowUnknownFields()
	return r
}

func readLibraryJSON(src io.Reader, verifyOnly bool) (Library, error) {
	var l Library
	in := &io.LimitedReader{R: src, N: maxLibrary + 1}
	r := libraryReader{Decoder: json.NewDecoder(in)}
	if verifyOnly {
		r.verifiedSample = audio.Wave([]byte{0, 0})
	}
	err := endJSON(r.Decoder, r.library(&l))
	if in.N == 0 {
		return Library{}, errLibrarySize
	}
	if err != nil {
		return Library{}, err
	}
	return l, nil
}

// Write JSON incrementally. A reusable encoder buffer bounds scratch space
// by the largest clip and preserves the exact compact v1 byte limit.
type libraryWriter struct {
	out  *bufio.Writer
	buf  bytes.Buffer
	enc  *json.Encoder
	err  error
	left int
}

func newLibraryWriter(out io.Writer) *libraryWriter {
	w := &libraryWriter{out: bufio.NewWriterSize(out, 64<<10), left: maxLibrary}
	w.enc = json.NewEncoder(&w.buf)
	return w
}
func (w *libraryWriter) raw(s string) {
	if w.err != nil {
		return
	}
	if len(s) > w.left {
		w.err = errLibrarySize
		return
	}
	w.left -= len(s)
	_, w.err = w.out.WriteString(s)
}
func (w *libraryWriter) value(x any) {
	if w.err != nil {
		return
	}
	w.buf.Reset()
	if w.err = w.enc.Encode(x); w.err != nil {
		return
	}
	b := bytes.TrimSuffix(w.buf.Bytes(), []byte{'\n'})
	if len(b) > w.left {
		w.err = errLibrarySize
		return
	}
	w.left -= len(b)
	_, w.err = w.out.Write(b)
}
func (w *libraryWriter) finish() error {
	if w.err != nil {
		return w.err
	}
	return w.out.Flush()
}
func writeList[T any](w *libraryWriter, values []T, emit func(T)) {
	if values == nil {
		w.raw("null")
		return
	}
	w.raw("[")
	for i, v := range values {
		if w.err != nil {
			return
		}
		if i != 0 {
			w.raw(",")
		}
		emit(v)
	}
	w.raw("]")
}
func (w *libraryWriter) profile(p Profile) {
	w.raw(`{"Name":`)
	w.value(p.Name)
	w.raw(`,"Wheels":`)
	writeList(w, p.Wheels, func(r Ring) {
		w.raw(`{"Name":`)
		w.value(r.Name)
		w.raw(`,"Kind":`)
		w.value(r.Kind)
		w.raw(`,"Key":`)
		w.value(r.Key)
		w.raw(`,"Random":`)
		w.value(r.Random)
		w.raw(`,"Enabled":`)
		w.value(r.Enabled)
		w.raw(`,"Items":`)
		writeList(w, r.Items, func(it Entry) {
			if it.Clip != nil {
				w.err = errClip
				return
			}
			w.value(it)
		})
		w.raw("}")
	})
	if p.StockID != "" {
		w.raw(`,"StockID":`)
		w.value(p.StockID)
	}
	w.raw("}")
}
func writeLibraryJSON(dst io.Writer, l Library) error {
	w := newLibraryWriter(dst)
	w.raw(fmt.Sprintf(`{"Version":%d,"Revision":%d,"Active":%d,"Packs":`, l.Version, l.Revision, l.Active))
	writeList(w, l.Packs, w.profile)
	w.raw(`,"RolePackNames":`)
	w.value(l.RolePackNames)
	w.raw(`,"StockVersion":`)
	w.value(l.StockVersion)
	w.raw(`,"Options":`)
	w.value(l.Options)
	if len(l.Stock) > 0 {
		w.raw(`,"Stock":`)
		w.value(l.Stock)
	}
	w.raw("}")
	return w.finish()
}
func writePack(dst io.Writer, p Profile) error {
	w := newLibraryWriter(dst)
	w.raw(`{"Version":1,"Pack":`)
	p.StockID = ""
	w.profile(p)
	w.raw("}")
	return w.finish()
}

// Publish the previous file byte-for-byte only after validating it. Invalid
// input must not replace a known good .bak. Write failures abort the save.
func backupLibrary(file string) error {
	prev, err := os.Open(file)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer prev.Close()
	var invalid = errors.New("invalid previous library")
	e := atomicWrite(file+".bak", func(dst *os.File) error {
		copyTo := bufio.NewWriterSize(dst, 64<<10)
		previous, readErr := readLibraryJSON(io.TeeReader(prev, copyTo), true)
		if readErr == nil {
			_, readErr = prepareDisk(previous)
		}
		if e := copyTo.Flush(); e != nil {
			return e
		}
		if readErr != nil {
			var ioErr *os.PathError
			if errors.As(readErr, &ioErr) {
				return readErr
			}
			return invalid
		}
		return nil
	})
	if e == invalid {
		return nil
	}
	return e
}
