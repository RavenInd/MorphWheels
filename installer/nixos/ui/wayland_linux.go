//go:build linux && amd64

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

// A small, fixed-size xdg-shell client for the pre-Nix bootstrap. It uses
// wl_shm, wl_compositor v3, wl_seat v1 and the stable xdg-shell v1 subset.
// We never reuse object IDs. There are two compositor-owned buffers at most.
const (
	stride = width * scale * 4
	size   = stride * height * scale
)

type packet struct {
	target, op int
	body       []byte
	err        error
}

func (p packet) arg(i int) int {
	if i*4+4 > len(p.body) {
		return 0
	}
	return int(binary.LittleEndian.Uint32(p.body[i*4:]))
}
func (p packet) str(i int) string {
	n := p.arg(i)
	start := (i + 1) * 4
	if n < 1 || start+n > len(p.body) {
		return ""
	}
	return string(p.body[start : start+n-1])
}
func recv(c io.Reader) (p packet) {
	var hdr [8]byte
	if _, p.err = io.ReadFull(c, hdr[:]); p.err != nil {
		return
	}
	p.target = int(binary.LittleEndian.Uint32(hdr[:]))
	p.op = int(binary.LittleEndian.Uint16(hdr[4:]))
	n := int(binary.LittleEndian.Uint16(hdr[6:]))
	if n < 8 || n%4 != 0 {
		p.err = errors.New("invalid Wayland frame")
		return
	}
	p.body = make([]byte, n-8)
	_, p.err = io.ReadFull(c, p.body)
	return
}

type wayland struct {
	conn                                                                     *net.UnixConn
	last                                                                     int
	err                                                                      error
	registry, compositor, shm, wm, seat, pointer, keyboard, shapeMgr, cursor int
	surface, xdg, top, enter, shape                                          int
	pixels                                                                   []byte
	buffers                                                                  [2]int
	used                                                                     [2]bool
	configured                                                               bool
}

func (w *wayland) next() int { w.last++; return w.last }

type fd int

func (w *wayland) send(id, op int, args ...any) {
	if w.err != nil {
		return
	}
	buf := make([]byte, 8, 72)
	put := func(v int) { buf = binary.LittleEndian.AppendUint32(buf, uint32(v)) }
	var rights []byte
	for _, v := range args {
		switch x := v.(type) {
		case int:
			put(x)
		case fd:
			rights = unix.UnixRights(int(x))
		case string:
			put(len(x) + 1)
			buf = append(buf, x...)
			buf = append(buf, 0)
			for len(buf)%4 != 0 {
				buf = append(buf, 0)
			}
		default:
			panic("wayland: unexpected argument")
		}
	}
	binary.LittleEndian.PutUint32(buf, uint32(id))
	binary.LittleEndian.PutUint32(buf[4:], uint32(len(buf)<<16|op))
	w.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	n, _, e := w.conn.WriteMsgUnix(buf, rights, nil)
	if e == nil && n != len(buf) {
		e = io.ErrShortWrite
	}
	w.err = e
}
func (w *wayland) init() error {
	w.registry = w.next()
	w.send(1, 1, w.registry)
	done := w.next()
	w.send(1, 0, done)
	w.conn.SetReadDeadline(time.Now().Add(6 * time.Second))
	defer w.conn.SetReadDeadline(time.Time{})
	for w.err == nil {
		p := recv(w.conn)
		if p.err != nil {
			return p.err
		}
		if p.target == done {
			break
		}
		if p.target == 1 && p.op == 0 {
			return errors.New(p.str(2))
		}
		if p.target != w.registry || p.op != 0 {
			continue
		}
		name := p.str(1)
		bind := func(to *int, version int) {
			if *to != 0 || p.arg(len(p.body)/4-1) < version {
				return
			}
			*to = w.next()
			w.send(w.registry, 0, p.arg(0), name, version, *to)
		}
		switch name {
		case "wl_shm":
			bind(&w.shm, 1)
		case "wl_compositor":
			bind(&w.compositor, 3)
		case "wl_seat":
			bind(&w.seat, 1)
		case "xdg_wm_base":
			bind(&w.wm, 1)
		case "wp_cursor_shape_manager_v1":
			bind(&w.shapeMgr, 1)
		}
	}
	if w.err != nil {
		return w.err
	}
	if w.wm == 0 || w.compositor == 0 || w.shm == 0 {
		return errors.New("incomplete Wayland globals")
	}
	w.surface = w.next()
	w.send(w.compositor, 0, w.surface)
	w.send(w.surface, 8, scale)
	w.xdg = w.next()
	w.send(w.wm, 2, w.xdg, w.surface)
	w.top = w.next()
	w.send(w.xdg, 1, w.top)
	w.send(w.top, 2, "MorphWheels · Установка")
	w.send(w.top, 3, "io.morphwheels.Setup")
	w.send(w.top, 7, width, height)
	w.send(w.top, 8, width, height)
	mem, e := unix.MemfdCreate("morphwheels-ui", unix.MFD_CLOEXEC)
	if e != nil {
		return e
	}
	defer unix.Close(mem)
	if e = unix.Ftruncate(mem, 2*size); e != nil {
		return e
	}
	w.pixels, e = unix.Mmap(mem, 0, 2*size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if e != nil {
		return e
	}
	pool := w.next()
	w.send(w.shm, 0, pool, fd(mem), 2*size)
	for i := range w.buffers {
		w.buffers[i] = w.next()
		w.send(pool, 0, w.buffers[i], i*size, width*scale, height*scale, stride, 1)
	}
	w.send(pool, 1)
	w.send(w.surface, 6)
	return w.err
}
func (w *wayland) render(m *model, c canvas) {
	if !m.dirty || !w.configured {
		return
	}
	for i, busy := range w.used {
		if busy {
			continue
		}
		c.paint(m)
		// XRGB8888 is B,G,R,x in native little-endian order.
		dst := w.pixels[i*size : (i+1)*size]
		for j := 0; j < size; j += 4 {
			px := c.Pix[j : j+4]
			dst[j], dst[j+1], dst[j+2], dst[j+3] = px[2], px[1], px[0], 255
		}
		w.send(w.surface, 1, w.buffers[i], 0, 0)
		w.send(w.surface, 2, 0, 0, width, height)
		w.send(w.surface, 6)
		w.used[i] = true
		m.dirty = false
		return
	}
}
func (w *wayland) event(m *model, p packet) {
	if p.err != nil {
		w.err = p.err
		return
	}
	switch p.target {
	case 1:
		if p.op == 0 {
			w.err = fmt.Errorf("Wayland: %s", p.str(2))
		}
	case w.wm:
		if p.op == 0 {
			w.send(w.wm, 3, p.arg(0))
		}
	case w.xdg:
		if p.op == 0 {
			w.send(w.xdg, 4, p.arg(0))
			w.configured = true
			m.dirty = true
		}
	case w.top:
		if p.op == 1 && m.page != "busy" {
			m.quit = true
		}
	case w.buffers[0]:
		w.used[0] = false
	case w.buffers[1]:
		w.used[1] = false
	case w.seat:
		if p.op != 0 {
			return
		}
		if p.arg(0)&1 != 0 && w.pointer == 0 {
			w.pointer = w.next()
			w.send(w.seat, 0, w.pointer)
			if w.shapeMgr != 0 {
				w.cursor = w.next()
				w.send(w.shapeMgr, 1, w.cursor, w.pointer)
			}
		}
		if p.arg(0)&2 != 0 && w.keyboard == 0 {
			w.keyboard = w.next()
			w.send(w.seat, 1, w.keyboard)
		}
	case w.keyboard:
		// We use evdev key numbers only. Reading without ancillary storage
		// discards/closes the unused wl_keyboard.keymap descriptor on Linux.
		if p.op == 3 && p.arg(3) == 1 {
			m.key(p.arg(2))
		}
	case w.pointer:
		prev := m.hit()
		point := func(i int) image.Point { return image.Pt(int(int32(p.arg(i)))>>8, int(int32(p.arg(i+1)))>>8) }
		switch p.op {
		case 0:
			w.enter = p.arg(0)
			w.shape = 0
			m.mouse = point(2)
		case 1:
			w.enter = 0
			m.mouse = image.Pt(-1, -1)
			m.pressed = ""
			m.dirty = true
		case 2:
			m.mouse = point(1)
		case 3:
			if p.arg(2) != 272 {
				return
			}
			if p.arg(3) == 1 {
				m.pressed = m.hit()
				m.focus = -1
				if m.pressed == "" && m.mouse.Y >= 0 && m.mouse.Y < 81 {
					w.send(w.top, 5, w.seat, p.arg(0))
				}
			} else {
				if m.pressed != "" && m.pressed == m.hit() {
					m.act(m.pressed)
				}
				m.pressed = ""
			}
			m.dirty = true
		case 4:
			if p.arg(1) == 0 {
				if int32(p.arg(2)) > 0 {
					m.moveLog(2)
				} else {
					m.moveLog(-2)
				}
			}
		}
		if prev != m.hit() {
			m.dirty = true
		}
	}
}
func connect() (*net.UnixConn, error) {
	if raw, ok := os.LookupEnv("WAYLAND_SOCKET"); ok {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 3 {
			return nil, errors.New("invalid WAYLAND_SOCKET")
		}
		os.Unsetenv("WAYLAND_SOCKET")
		f := os.NewFile(uintptr(n), "wayland")
		defer f.Close()
		c, e := net.FileConn(f)
		if e != nil {
			return nil, e
		}
		u, ok := c.(*net.UnixConn)
		if !ok {
			c.Close()
			return nil, errors.New("expected Unix socket")
		}
		return u, nil
	}
	path := os.Getenv("WAYLAND_DISPLAY")
	if !filepath.IsAbs(path) {
		path = filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), path)
	}
	return net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
}
func display(m *model) error {
	conn, e := connect()
	if e != nil {
		return e
	}
	w := wayland{conn: conn, last: 1}
	defer func() {
		conn.Close()
		if w.pixels != nil {
			unix.Munmap(w.pixels)
		}
	}()
	if e = w.init(); e != nil {
		return e
	}
	c := canvas{image.NewRGBA(image.Rect(0, 0, width*scale, height*scale))}
	inbox := make(chan packet, 32)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			p := recv(conn)
			select {
			case inbox <- p:
			case <-stop:
				return
			}
			if p.err != nil {
				return
			}
		}
	}()
	ticker := time.NewTicker(time.Second / 20)
	defer ticker.Stop()
	for w.err == nil && !m.quit {
		select {
		case p := <-inbox:
			w.event(m, p)
		case v := <-m.updates:
			m.update(v)
		case <-ticker.C:
			if m.page == "busy" {
				m.tick++
				m.dirty = true
			}
		}
		if w.cursor != 0 && w.enter != 0 {
			shape := 1
			if m.hit() != "" {
				shape = 4
			}
			if shape != w.shape {
				w.send(w.cursor, 1, w.enter, shape)
				w.shape = shape
			}
		}
		w.render(m, c)
	}
	return w.err
}
