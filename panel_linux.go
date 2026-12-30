package main

import (
	"errors"
	"fmt"
	"github.com/ebitengine/purego"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"syscall"
)

const panelArg = "-native-client"

var panelURL = regexp.MustCompile(`^http://127\.0\.0\.1:47381/#[0-9a-f]{48}$`)

func panelFile() (string, error) {
	root, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(root, "GachiDuo", "active"), nil
}
func openPanel(url string) error {
	path, e := panelFile()
	if e != nil {
		return e
	}
	data, e := os.ReadFile(path)
	if e != nil || !panelURL.MatchString(url) || url != string(data) {
		return errors.New("Сеанс редактора недоступен")
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	cmd := exec.Command(exe, panelArg)
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if _, set := os.LookupEnv("WEBKIT_DISABLE_DMABUF_RENDERER"); !set {
			cmd.Env = append(os.Environ(), "WEBKIT_DISABLE_DMABUF_RENDERER=1")
		}
	}
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
func nativeClient() bool { return len(os.Args) == 2 && os.Args[1] == panelArg }

// A distinct GUI process keeps GTK/WebKit on its main thread, apart from the overlay.
func runPanel() error {
	path, e := panelFile()
	if e != nil {
		return e
	}
	data, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	url := string(data)
	if !panelURL.MatchString(url) {
		return errors.New("Неверный адрес редактора")
	}
	lock, e := os.OpenFile(path+".window", os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer lock.Close()
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_NB|syscall.LOCK_EX); e != nil {
		if e == syscall.EWOULDBLOCK {
			return writeAtomic(path+".present", []byte("1"))
		}
		return e
	}
	var init func(uintptr, uintptr) int32
	var window func(int32) uintptr
	var title, icon, load func(uintptr, string)
	var size, minimum func(uintptr, int32, int32)
	var add func(uintptr, uintptr)
	var show, present, unref, ignore func(uintptr)
	var main, quit func()
	var connect func(uintptr, string, uintptr, uintptr, uintptr, uint32) uint64
	var timer func(uint32, uintptr, uintptr) uint32
	var ephemeral func() uintptr
	var newView, action, request func(uintptr) uintptr
	var uri func(uintptr) string
	if e = linkLibrary("libgtk-3.so.0", map[string]any{
		"gtk_init_check": &init, "gtk_window_new": &window, "gtk_window_set_title": &title, "gtk_window_set_icon_name": &icon,
		"gtk_window_set_default_size": &size, "gtk_widget_set_size_request": &minimum, "gtk_container_add": &add,
		"gtk_widget_show_all": &show, "gtk_window_present": &present, "gtk_main": &main, "gtk_main_quit": &quit,
		"g_signal_connect_data": &connect, "g_timeout_add": &timer, "g_object_unref": &unref,
	}); e != nil {
		return e
	}
	if e = linkLibrary("libwebkit2gtk-4.1.so.0", map[string]any{
		"webkit_web_context_new_ephemeral": &ephemeral, "webkit_web_view_new_with_context": &newView,
		"webkit_web_view_load_uri": &load, "webkit_policy_decision_ignore": &ignore,
		"webkit_navigation_policy_decision_get_navigation_action": &action,
		"webkit_navigation_action_get_request":                    &request, "webkit_uri_request_get_uri": &uri,
	}); e != nil {
		return e
	}
	if init(0, 0) == 0 {
		return errors.New("GTK не смог открыть дисплей")
	}
	w := window(0)
	ctx := ephemeral()
	if w == 0 || ctx == 0 {
		return errors.New("GTK/WebKit недоступен")
	}
	v := newView(ctx)
	unref(ctx)
	if v == 0 {
		return errors.New("Не создан редактор WebKit")
	}
	title(w, "MorphWheels")
	icon(w, "morphwheels")
	size(w, 1140, 760)
	minimum(w, 690, 480)
	add(w, v)
	connect(w, "destroy", purego.NewCallback(func(_, _ uintptr) uintptr { quit(); return 0 }), 0, 0, 0)
	connect(v, "decide-policy", purego.NewCallback(func(_, d, kind, _ uintptr) uintptr {
		if kind == 2 {
			return 0
		}
		if kind == 0 {
			a := action(d)
			if a != 0 {
				r := request(a)
				if r != 0 {
					u := uri(r)
					if u == url || u == "http://127.0.0.1:47381/" {
						return 0
					}
				}
			}
		}
		ignore(d)
		return 1
	}), 0, 0, 0)
	var failure error
	connect(v, "web-process-terminated", purego.NewCallback(func(_, reason, _ uintptr) uintptr {
		failure = fmt.Errorf("WebKit остановлен (%d)", reason)
		quit()
		return 0
	}), 0, 0, 0)
	timer(500, purego.NewCallback(func(_ uintptr) uintptr {
		now, err := os.ReadFile(path)
		if err != nil || string(now) != url {
			quit()
			return 0
		}
		if os.Remove(path+".present") == nil {
			present(w)
		}
		return 1
	}), 0)
	load(v, url)
	show(w)
	main()
	return failure
}

func reopenPanel(url string) error { return openPanel(url) }
