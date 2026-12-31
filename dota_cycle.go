package main

import (
	"strings"
	"time"

	"example.com/gachiduo/internal/audio"
)

// RestartProof requires 1.5 s between the observed return and next stop.
// Leave room for the first command and the WASAPI notification burst.
const dotaSwitchInterval = 1750 * time.Millisecond
const commandLifetime = 650 * time.Millisecond

const osMic = "#OS_Default_Device"

type dotaSwitch struct {
	first, back string
	saved       string
}

func switchPlan(v voiceConfig, id string, list []audio.Endpoint) (dotaSwitch, bool) {
	var d audio.Endpoint
	for _, item := range list {
		if item.Input && strings.EqualFold(item.ID, id) {
			if d.ID != "" {
				return dotaSwitch{}, false
			}
			d = item
		}
	}
	cmd := restartText(d, list)
	if !micEndpoint.MatchString(id) || cmd == "" || len(d.Name) > 200 {
		return dotaSwitch{}, false
	}
	old := v.previous
	if v.add {
		old = ""
	}
	plan := dotaSwitch{saved: old}
	switch {
	case old == "" || strings.EqualFold(old, osMic):
		plan.first = d.Name
		plan.back = osMic
		if old != "" {
			plan.back = old
		}
	case old == d.Name || captureID.MatchString(old) && strings.EqualFold(old, id):
		plan.first = osMic
		plan.back = old
	default:
		return dotaSwitch{}, false
	}
	return plan, true
}

func (p dotaSwitch) unchanged(v voiceConfig) bool {
	return v.previous == p.saved || v.previous == p.first
}

func (p dotaSwitch) command(back bool) []byte {
	name := p.first
	if back {
		name = p.back
	}
	return []byte("// MorphWheels temporary input v1\r\nvoice_device_override \"" + name + "\"\r\n")
}

// This state machine only reports keyboard delivery. Neither a successful
// tap nor a second tap is evidence that Dota applied a setting or owns SFX.
func (c *policyCycle) gameSwitch(b inputBridge, plan dotaSwitch, guard func(bool) bool, tap func() bool, wait func(time.Duration)) {
	r := &c.report
	r.Method = "dota"
	r.Step = "dota_unavailable"
	if !b.installed() || policyPending(c.record) {
		return
	}
	for role := 0; role <= 1; role++ {
		v, ok := c.read(role)
		if !ok {
			r.Step = "read_failed"
			return
		}
		if v != "" {
			r.Step = "custom_input"
			return
		}
	}
	for _, back := range []bool{false, true} {
		if back {
			// Cancellation after a first tap must not discard the return request.
			r.Step = "dota_check_input"
		} else if !c.allow() {
			r.Step = "cancelled"
			return
		}
		if !guard(back) || !b.installed() {
			return
		}
		data := plan.command(back)
		if exclusiveFile(b.commandPath(), data) != nil {
			return
		}
		delivered := false
		if exactBridgeFile(b.commandPath(), data) && (back || c.allow()) {
			c.markSwitch(back)
			delivered = tap()
		}
		if delivered {
			r.Taps++
			r.Step = "dota_check_input"
			// Give the foreground game time to load the small script before removal.
			wait(commandLifetime)
		}
		if cleanupVoiceCFG(b.commandPath(), data) != nil || !delivered {
			return
		}
		if !back {
			wait(dotaSwitchInterval - commandLifetime)
		}
	}
	r.Step = "applied"
}

func (lib Library) insertUsed() bool {
	check := func(keys ...string) bool {
		for _, k := range keys {
			if reservedInsert.MatchString(k) {
				return true
			}
		}
		return false
	}
	o := lib.Options
	if check(o.VoiceKey, o.TeamKey, o.AllKey) {
		return true
	}
	for _, pack := range lib.Packs {
		for _, ring := range pack.Wheels {
			if check(ring.Key, ring.Random) {
				return true
			}
		}
	}
	return false
}
