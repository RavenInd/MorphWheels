package main

import (
	"context"
	"example.com/gachiduo/internal/render"
	"example.com/gachiduo/internal/wheel"
	"fmt"
	"github.com/ebitengine/purego"
	"runtime"
	"time"
	"unsafe"
)

// Native windows and their signals run on the locked GTK thread.
// Keep one trampoline and one reference per shared library across retries.
type gtkHandler func(uintptr, uintptr, uintptr) uintptr

var gtkHandlers = map[uintptr]gtkHandler{}
var gtkDispatch = purego.NewCallback(func(w, ev, id uintptr) uintptr {
	if fn := gtkHandlers[id]; fn != nil {
		return fn(w, ev, 0)
	}
	return 0
})
var gtkLibs = map[string]uintptr{}

func linkLibrary(soname string, symbols map[string]any) error {
	h := gtkLibs[soname]
	if h == 0 {
		var e error
		h, e = purego.Dlopen(soname, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if e != nil {
			return e
		}
		gtkLibs[soname] = h
	}
	for s, f := range symbols {
		fn, err := purego.Dlsym(h, s)
		if err != nil {
			return err
		}
		purego.RegisterFunc(f, fn)
	}
	return nil
}
func gtkKey(v uint32) wheel.Key {
	switch v {
	case 0xffc5:
		return wheel.All
	case 0xffc7:
		return wheel.Team
	case 0xffc8:
		return wheel.Sound
	}
	return 0
}
func native(ctx context.Context, a *app) error {
	if a.overlay {
		if e := linkLibrary("libgtk-layer-shell.so.0", nil); e != nil {
			return e
		}
	}
	var initCheck func(uintptr, uintptr) int32
	var create func(int32) uintptr
	var titleSet func(uintptr, string)
	var fixed, paintable, op func(uintptr, int32)
	var resize, setSize func(uintptr, int32, int32)
	var masks func(uintptr, int32)
	var show, hide, queue, destroy, paint, surfaceDestroy func(uintptr)
	var pending func() int32
	var tick func(int32) int32
	var connect func(uintptr, string, uintptr, uintptr, uintptr, uint32) uintptr
	var coords func(uintptr, *float64, *float64) int32
	var keyval func(uintptr, *uint32) int32
	var screen, visual func(uintptr) uintptr
	var setVisual func(uintptr, uintptr)
	var surface func(unsafe.Pointer, int32, int32, int32, int32) uintptr
	var source func(uintptr, uintptr, float64, float64)
	if e := linkLibrary("libgtk-3.so.0", map[string]any{
		"gtk_init_check": &initCheck, "gtk_window_new": &create, "gtk_window_set_title": &titleSet, "gtk_window_set_resizable": &fixed, "gtk_widget_set_size_request": &setSize, "gtk_window_resize": &resize,
		"gtk_widget_add_events": &masks, "gtk_widget_show": &show, "gtk_widget_hide": &hide, "gtk_widget_queue_draw": &queue, "gtk_widget_destroy": &destroy,
		"gtk_events_pending": &pending, "gtk_main_iteration_do": &tick, "g_signal_connect_data": &connect,
		"gdk_event_get_coords": &coords, "gdk_event_get_keyval": &keyval, "gtk_widget_get_screen": &screen, "gdk_screen_get_rgba_visual": &visual,
		"gtk_widget_set_visual": &setVisual, "gtk_widget_set_app_paintable": &paintable, "cairo_image_surface_create_for_data": &surface, "cairo_surface_destroy": &surfaceDestroy,
		"cairo_set_source_surface": &source, "cairo_set_operator": &op, "cairo_paint": &paint,
	}); e != nil {
		return fmt.Errorf("GTK 3: %w", e)
	}
	if initCheck(0, 0) == 0 {
		return fmt.Errorf("нет графического сеанса GTK 3")
	}
	win := create(0)
	if win == 0 {
		return fmt.Errorf("GTK не создал окно")
	}
	defer clear(gtkHandlers)
	defer destroy(win)
	titleSet(win, title)
	fixed(win, 0)
	paintable(win, 1)
	width, height := a.size()
	setSize(win, int32(width), int32(height))
	var portal *portal
	binds, actions := portalBindings(a.active)
	var nextCheck time.Time
	var epoch uint64
	var target string
	if a.overlay {
		var init func(uintptr)
		var layer, keyboard func(uintptr, uint32)
		var supported func() int32
		var ns func(uintptr, string)
		if e := linkLibrary("libgtk-layer-shell.so.0", map[string]any{
			"gtk_layer_init_for_window": &init, "gtk_layer_set_layer": &layer, "gtk_layer_set_keyboard_mode": &keyboard,
			"gtk_layer_is_supported": &supported, "gtk_layer_set_namespace": &ns,
		}); e != nil {
			return e
		}
		if supported() == 0 {
			return fmt.Errorf("нет поддержки Layer Shell")
		}
		v := visual(screen(win))
		if v == 0 {
			return fmt.Errorf("RGBA недоступен")
		}
		setVisual(win, v)
		init(win)
		ns(win, "gachiduo")
		layer(win, 3)
		keyboard(win, 0)
		p, e := openPortal(ctx, binds)
		if e != nil {
			return e
		}
		portal = p
		defer func() { portal.close() }()
		if a.st != nil {
			a.st.ready.Store(true)
			a.st.issue.Store("")
			canInput := func() bool { return a.inputAllowed() && !portal.failed.Load() && portal.epoch.Load() == epoch }
			a.ptt = func(key string) (func() error, error) { return portal.pressVoice(target, key, canInput) }
			a.deliver = func(_ wheel.Key, label, bind string) error {
				if a.active.lib.Options.TextMode == "send" {
					return portal.chat(target, bind, label, canInput)
				}
				return copyText(label)
			}
		}
	}
	running := true
	visible := false
	var frame []byte
	on := func(name string, callback func(uintptr, uintptr, uintptr) uintptr) {
		id := uintptr(len(gtkHandlers) + 1)
		gtkHandlers[id] = callback
		connect(win, name, gtkDispatch, id, 0, 0)
	}
	on("delete-event", func(_, _, _ uintptr) uintptr { running = false; return 1 })
	on("draw", func(_, cr, _ uintptr) uintptr {
		if len(frame) > 0 {
			s := surface(unsafe.Pointer(&frame[0]), 0, int32(width), int32(height), int32(width*4))
			op(cr, 1)
			source(cr, s, 0, 0)
			paint(cr)
			surfaceDestroy(s)
			runtime.KeepAlive(frame)
		}
		return 1
	})
	masks(win, (1<<2)|(1<<12)|(1<<13)|(1<<14)|(1<<15)|(1<<16))
	outside := wheel.Point{X: 9999}
	pos := outside
	var first bool
	motion := func(_, event, _ uintptr) uintptr {
		var x, y float64
		if coords(event, &x, &y) != 0 {
			pos = a.point(int(x), int(y))
			if first && a.g.Active != 0 {
				a.g.Rebase(pos)
				first = false
			}
			a.move(pos)
		}
		return 0
	}
	on("motion-notify-event", motion)
	on("enter-notify-event", motion)
	on("leave-notify-event", func(_, _, _ uintptr) uintptr { pos = outside; a.move(pos); return 0 })
	if !a.overlay {
		on("focus-out-event", func(_, _, _ uintptr) uintptr { a.abort(); a.g = wheel.Gesture{}; pos = outside; return 0 })
		for _, down := range []bool{false, true} {
			name := "key-release-event"
			if down {
				name = "key-press-event"
			}
			on(name, func(_, event, _ uintptr) uintptr {
				var v uint32
				if keyval(event, &v) == 0 {
					return 0
				}
				if v == 0xff1b && down {
					a.abort()
					return 1
				}
				if v == 0xff09 && down {
					a.swap()
					return 1
				}
				if v == 0xffc6 || v == 0xffc9 {
					if v == 0xffc6 {
						a.quick(wheel.Team, down)
					} else {
						a.quick(wheel.Sound, down)
					}
					return 1
				}
				k := gtkKey(v)
				if k == 0 {
					return 0
				}
				if down {
					a.down(k, pos)
					first = pos == outside
				} else {
					a.up(k, pos, true)
				}
				return 1
			})
		}
	}
	for running && ctx.Err() == nil {
		for n := 0; pending() != 0 && n < 100; n++ {
			tick(0)
		}
		if a.overlay {
			if a.st != nil {
				if !a.st.matchAllowed() && (a.trigger != "" || a.cancel != nil) {
					if a.cancel != nil {
						a.releaseVoice("cancelled", routeFail("PT01", "Пропало подтверждение активного матча", false))
					}
					a.abort()
				}
				if a.syncLibrary() {
					if w, h := a.size(); w != width {
						frame = nil
						pos = outside
						first = true
						if visible {
							hide(win)
							visible = false
						}
						width, height = w, h
						setSize(win, int32(w), int32(h))
						resize(win, int32(w), int32(h))
					}
					newBinds, newActions := portalBindings(a.active)
					if fmt.Sprint(newBinds) != fmt.Sprint(binds) {
						portal.close()
						next, e := openPortal(ctx, newBinds)
						if e != nil {
							return e
						}
						portal = next
						binds = newBinds
						actions = newActions
					}
				}
				if time.Now().After(nextCheck) {
					a.st.observeGame(runningDotaPID(), true)
					nextCheck = time.Now().Add(4 * time.Second)
				}
			}
			if portal.failed.Load() || !portal.bus.Connected() {
				a.abort()
				return fmt.Errorf("Hyprland или D-Bus отключён")
			}
			if epoch != portal.epoch.Load() && (a.trigger != "" || a.cancel != nil || a.g.Active != 0) {
				if a.cancel != nil {
					a.releaseVoice("cancelled", routeFail("PT02", "Hyprland сообщил о смене окна или рабочего стола", false))
				}
				a.abort()
			}
			select {
			case sig := <-portal.ch:
				if sig == nil || portal.closed(sig) {
					a.abort()
					return fmt.Errorf("портал закрыл сессию")
				}
				k, down, esc := portal.event(sig)
				if esc {
					a.abort()
				}
				if a.st != nil {
					if sig.Sender != portal.owner || sig.Path != portalRoot || len(sig.Body) < 2 || sig.Body[0] != portal.session || (sig.Name != api+".Activated" && sig.Name != api+".Deactivated") {
						break
					}
					id, _ := sig.Body[1].(string)
					hot, exists := actions[id]
					if !exists {
						break
					}
					if sig.Name == api+".Activated" {
						if a.trigger == hot {
							break
						}
						epoch = portal.epoch.Load()
						target = portal.focus()
						if target != "" && epoch == portal.epoch.Load() {
							pos = outside
							first = true
							a.begin(hot, pos)
						}
					} else {
						ok := (a.quickMode || visible && !first) && target != "" && target == portal.focus() && epoch == portal.epoch.Load() && !portal.failed.Load()
						a.directTarget = target
						a.finish(hot, pos, ok)
					}
				} else if k != 0 {
					if down {
						if a.g.Active == 0 {
							epoch = portal.epoch.Load()
							target = portal.focus()
							pos = outside
							first = true
						}
						if target != "" && epoch == portal.epoch.Load() {
							a.down(k, pos)
						} else {
							a.g.Down(k, 0, 0, pos, time.Now(), false)
						}
					} else {
						valid := a.g.Active == k && visible && !first && target != "" && target == portal.focus() && epoch == portal.epoch.Load() && !portal.failed.Load()
						a.up(k, pos, valid)
					}
				}
			default:
			}
		}
		if a.g.Active != 0 {
			a.move(pos)
			if a.g.Active == 0 {
				a.trigger = ""
			}
		}
		a.poll()
		if a.dirty {
			m := a.draw()
			if m == nil {
				if visible {
					hide(win)
					visible = false
				}
				frame = nil
			} else {
				frame = render.BGRA(m)
				if !visible {
					show(win)
					visible = true
				}
				queue(win)
			}
		}
		if a.g.Active != 0 {
			time.Sleep(time.Millisecond * 4)
		} else {
			time.Sleep(time.Millisecond * 12)
		}
	}
	return nil
}
