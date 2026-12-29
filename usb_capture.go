package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"sync"
	"time"

	"example.com/gachiduo/internal/audio"
)

type usbInput interface {
	io.ReadCloser
	Discontinuities() int
}

var usbOpen func(string) (usbInput, error)
var usbAbsent func(string) bool
var errUSBInput = errors.New("Не удалось открыть выбранный вход WASAPI")

// Downmix the native 48 kHz float stream locally. Only the mono reference
// and samples for this pass are kept in memory until correlation finishes.
type usbStereo struct {
	usbInput
	scratch [480 * 8]byte
}

func (s *usbStereo) Read(dst []byte) (int, error) {
	if len(dst)%2 != 0 || len(dst) > len(s.scratch)/4 {
		return 0, io.ErrShortBuffer
	}
	buf := s.scratch[:4*len(dst)]
	defer clear(buf)
	if _, err := io.ReadFull(s.usbInput, buf); err != nil {
		return 0, err
	}
	for i := 0; i < len(dst); i += 2 {
		pair := buf[4*i:]
		v := (math.Float32frombits(binary.LittleEndian.Uint32(pair)) + math.Float32frombits(binary.LittleEndian.Uint32(pair[4:]))) * .5
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return 0, errUSBInput
		}
		binary.LittleEndian.PutUint16(dst[i:], uint16(int16(max(-1, min(1, v))*32767)))
	}
	return len(dst), nil
}

type usbPass struct {
	Format              string
	Nonzero             int
	Receipt             probeReceipt
	Match               usbMatch
	FirstMS, TimeMS     int64
	Frames, Gaps, Stale int
}

// Only called after explicit consent in the audio panel. No playback sink,
// user-supplied PCM, key event or microphone data in the report.
func measureUSB(parent context.Context, q *quadRun, id string, packet, previous []byte, open func(string) (usbInput, error)) (p usbPass, err error) {
	start := time.Now()
	defer func() { p.TimeMS = time.Since(start).Milliseconds() }()
	ctx, cancel := context.WithTimeout(parent, 9*time.Second)
	defer cancel()
	if ctx.Err() != nil || !q.active() || id == "" {
		return p, errUSBInput
	}
	in, e := open(id)
	if e != nil {
		if errors.Is(e, errUSBInput) {
			return p, e
		}
		return p, errUSBInput
	}
	p.Format = "48000 Гц × 1 PCM16"
	if _, ok := in.(*usbStereo); ok {
		p.Format = "48000 Гц × 2 float"
	}
	closeInput := sync.OnceFunc(func() { _ = in.Close() })
	stopClose := context.AfterFunc(ctx, closeInput)
	defer func() { stopClose(); closeInput() }()
	const chunk = audio.Rate * 2 / 100 // 10 ms
	raw := make([]byte, chunk*900)
	defer clear(raw)
	used := 0
	read := func() error {
		if used+chunk > len(raw) {
			return errors.New("Превышен лимит данных WASAPI")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := io.ReadFull(in, raw[used:used+chunk]); err != nil {
			return errors.New("Прервался поток WASAPI")
		}
		used += chunk
		p.Frames = used / 2
		return nil
	}
	// Capture a short baseline before publishing. Do not wait for speech.
	for i := 0; i < 24; i++ {
		if err = read(); err != nil {
			return p, err
		}
		if i == 0 {
			p.FirstMS = time.Since(start).Milliseconds()
		}
	}
	for j := 0; j < used; j += 2 {
		if binary.LittleEndian.Uint16(raw[j:]) != 0 {
			p.Nonzero++
		}
	}
	gaps := in.Discontinuities()
	if len(previous) >= 2*usbStamp {
		p.Stale = usbFind(raw[:used], previous[:2*usbStamp], 0, used/2).score
		if p.Stale >= 550 {
			return p, errors.New("До новой передачи обнаружена прежняя начальная метка")
		}
	}
	// Drain the capture endpoint while the stock IPC producer is blocked on
	// consumption. Always join it before releasing the stream or returning.
	var receipt probeReceipt
	done := make(chan error, 1)
	go func() { done <- q.transfer(ctx, packet, nil, &receipt) }()
	var transferErr error
readLoop:
	for {
		select {
		case transferErr = <-done:
			break readLoop
		default:
		}
		if err = read(); err != nil {
			cancel()
			transferErr = <-done
			break
		}
	}
	p.Receipt = receipt
	if err != nil {
		return p, err
	}
	if transferErr != nil {
		switch receipt.Code {
		case 1:
			return p, errors.New("Оставь окно MorphWheels на переднем плане")
		case 2, 3, 4:
			return p, errors.New("Проверь вход и закрой другие приложения записи")
		case 5:
			return p, errors.New("Включи звук микрофона и проверь его громкость")
		case 11:
			return p, errors.New(discordConflict)
		case 7:
			return p, errors.New("Эффект не подключился к входу")
		}
		return p, errors.New("Помощник не подтвердил передачу")
	}
	if !receipt.Started || !receipt.Ack || receipt.Blocks == 0 {
		return p, errors.New("Нет подтверждения обработки фразы")
	}
	for i := 0; i < 22; i++ {
		if err = read(); err != nil {
			return p, err
		}
	}
	p.Gaps = in.Discontinuities() - gaps
	closeInput()
	p.Match = matchUSB(raw[:used], packet)
	if !p.Match.ok() {
		return p, errors.New("Сигнал фразы не подтверждён. Проверь показатели совпадения")
	}
	if p.Gaps != 0 {
		return p, errors.New("Обнаружен разрыв потока во время фразы")
	}
	return p, ctx.Err()
}
