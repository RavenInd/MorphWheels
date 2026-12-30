package main

import (
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
)

// The pinned WebView2 package exposes the interfaces, but has no Go wrappers
// for these methods. Use their published, immutable COM layouts. Only use the
// v3 slots on a successful QueryInterface for ICoreWebView2_3.
type core3Table struct {
	base               [3 + 58 + 7]edge.ComProc // IUnknown, ICoreWebView2, ICoreWebView2_2
	trySuspend, resume edge.ComProc
}
type controllerTable struct {
	base  [3 + 21]edge.ComProc // up to and including NotifyParentWindowPositionChanged
	close edge.ComProc
}

func closeController(app *edge.Chromium) {
	app.ShuttingDown()
	if c := app.GetController(); c != nil {
		table := *(**controllerTable)(unsafe.Pointer(c))
		table.close.Call(uintptr(unsafe.Pointer(c)))
	}
}

// A process-wide stateless callback outlives asynchronous completions, even
// if the HWND has already been restored or destroyed. Do not retain a view.
var suspendIID = edge.NewGUID("{00F206A7-9D17-4605-91F6-4E8E4DE192E3}")
var unknownIID = edge.NewGUID("{00000000-0000-0000-C000-000000000046}")

type suspendSink struct{ table *[4]edge.ComProc }

var suspendMethods = [4]edge.ComProc{
	edge.NewComProc(func(self *suspendSink, id *edge.GUID, out **suspendSink) uintptr {
		if id == nil || out == nil {
			return 0x80004003
		}
		*out = nil
		if *id != *suspendIID && *id != *unknownIID {
			return 0x80004002
		}
		*out = self
		return 0
	}),
	edge.NewComProc(func(*suspendSink) uintptr { return 2 }),
	edge.NewComProc(func(*suspendSink) uintptr { return 1 }),
	edge.NewComProc(func(_ *suspendSink, hr, ok uintptr) uintptr {
		if int32(hr) >= 0 && ok != 0 {
			trace("WebView2 suspended")
		} else {
			trace("WebView2 suspension declined")
		}
		return 0
	}),
}
var suspension = suspendSink{&suspendMethods}

const suspendTimer = 0x4d58

type panelPower struct{ armed, requested bool }

func (p *panelPower) hide(h uintptr, app *edge.Chromium) {
	if p.armed || p.requested {
		return
	}
	if app.Hide() != nil {
		return
	}
	// Don't put the renderer to sleep on a fast minimize/restore.
	p.armed = win("SetTimer", h, suspendTimer, 4000, 0) != 0
}
func (p *panelPower) cancel(h uintptr) {
	if p.armed {
		win("KillTimer", h, suspendTimer)
		p.armed = false
	}
}
func (p *panelPower) sleep(h uintptr, app *edge.Chromium) {
	if !p.armed {
		return
	}
	p.cancel(h)
	if win("IsIconic", h) == 0 {
		return
	}
	core := app.GetICoreWebView2_3()
	if core == nil {
		trace("WebView2 hide only")
		return
	}
	defer core.Release()
	table := *(**core3Table)(unsafe.Pointer(core))
	hr, _, _ := table.trySuspend.Call(uintptr(unsafe.Pointer(core)), uintptr(unsafe.Pointer(&suspension)))
	p.requested = int32(hr) >= 0
	if !p.requested {
		trace("WebView2 suspension unavailable")
	}
}
func (p *panelPower) wake(h uintptr, app *edge.Chromium) {
	p.cancel(h)
	if p.requested {
		p.requested = false
		if core := app.GetICoreWebView2_3(); core != nil {
			table := *(**core3Table)(unsafe.Pointer(core))
			table.resume.Call(uintptr(unsafe.Pointer(core)))
			core.Release()
		}
	}
	// Making the controller visible also resumes it if a pending suspension
	// completed during the restore. A callback never hides the window.
	app.Resize()
	if e := app.Show(); e != nil {
		trace("WebView2 restore failed")
		win("PostMessageW", h, 0x10, 0, 0)
	}
}
