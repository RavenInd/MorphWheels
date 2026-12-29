package main

import (
	"bytes"
	"os"
	"strings"
	"time"
)

// A separate process owns the temporary Windows setting. The route helper
// remains the only authority on whether a clip may be sent.
const policyArg = "-d11-input-cycle"

var policyWorker func()

// The saved value can lag a live menu change. It is descriptive only.
// Windows and the helper must independently confirm the active endpoint.
func savedDotaInput(v voiceConfig, err error, id, name string) string {
	if err != nil {
		return "unknown"
	}
	if v.add || v.previous == "" || strings.EqualFold(v.previous, "#OS_Default_Device") {
		return "default"
	}
	if strings.EqualFold(v.previous, id) || strings.EqualFold(v.previous, name) {
		return "explicit"
	}
	return "different"
}

type policyReport struct {
	Saved    string `json:"savedDotaInput,omitempty"`
	Step     string `json:"step"`
	HRESULT  uint32 `json:"hresult,omitempty"`
	Writes   int    `json:"writes"`
	Restored bool   `json:"restored"`
	First    bool   `json:"first"`
	Second   bool   `json:"second"`
	Ready    bool   `json:"ready"`
}

type appPolicy interface {
	read(role int) (string, uint32)
	set(role int, device string) uint32
}

const capturePrefix = `\\?\SWD#MMDEVAPI#`
const captureSuffix = `#{2eef81be-33fa-4800-9670-1cd474972c3f}`

// A getter may return the interface path or the MMDevice ID.
func assignedCapture(v, id string) bool {
	return strings.EqualFold(v, id) || strings.EqualFold(v, capturePrefix+id+captureSuffix)
}

type policyCycle struct {
	api    appPolicy
	record string
	report policyReport
	// allow includes the parent cancellation signal. Cancellation stops new
	// assignments, never recovery. The latter has its own process lifetime guard.
	allow func() bool
	hold  func(time.Duration)
}

func (p *policyCycle) read(role int) (string, bool) {
	v, hr := p.api.read(role)
	if hr != 0 {
		p.report.HRESULT = hr
		return "", false
	}
	return v, true
}
func (p *policyCycle) set(role int, target string) bool {
	if hr := p.api.set(role, target); hr != 0 {
		p.report.HRESULT = hr
		return false
	}
	return true
}
func policyRecord(id string) []byte { return []byte("MorphWheels D11 capture v1\n" + id + "\n") }
func (p *policyCycle) pending() (string, bool) {
	raw, e := readVCFG(p.record)
	if e != nil {
		return "", false
	}
	lines := strings.Split(string(raw), "\n")
	if len(lines) != 3 || !micEndpoint.MatchString(lines[1]) || !bytes.Equal(raw, policyRecord(lines[1])) {
		return "", false
	}
	return lines[1], true
}

// Restore only the exact device saved in our exclusive rollback record.
// If the user picked a different device meanwhile it takes precedence.
func (p *policyCycle) restore(id string) {
	saved, ok := p.pending()
	if !ok || saved != id {
		p.report.Step = "restore_pending"
		return
	}
	edited := false
	for role := 1; role >= 0; role-- {
		v, ok := p.read(role)
		if !ok {
			p.report.Step = "restore_pending"
			return
		}
		if v == "" {
			continue
		}
		if !assignedCapture(v, id) {
			edited = true
			continue
		}
		if !p.set(role, "") {
			p.report.Step = "restore_pending"
			return
		}
	}
	for role := 0; role <= 1; role++ {
		v, ok := p.read(role)
		if !ok || assignedCapture(v, id) {
			p.report.Step = "restore_pending"
			return
		}
		if v != "" {
			edited = true
		}
	}
	if cleanupVoiceCFG(p.record, policyRecord(id)) != nil {
		p.report.Step = "restore_pending"
		return
	}
	if edited {
		p.report.Step = "user_changed"
		return
	}
	p.report.Restored = true
}

func (p *policyCycle) apply(id string) {
	if !micEndpoint.MatchString(id) || !p.allow() {
		p.report.Step = "cancelled"
		return
	}
	// Never displace existing per-app preferences. Console and multimedia
	// can be aliases, so re-read before every write. No render or global calls.
	for role := 0; role <= 1; role++ {
		v, ok := p.read(role)
		if !ok {
			p.report.Step = "read_failed"
			return
		}
		if v != "" {
			p.report.Step = "custom_input"
			return
		}
	}
	if exclusiveFile(p.record, policyRecord(id)) != nil {
		p.report.Step = "record_failed"
		return
	}
	attempted := false
	defer func() {
		if attempted {
			p.restore(id)
		} else if cleanupVoiceCFG(p.record, policyRecord(id)) != nil {
			p.report.Step = "restore_pending"
		}
	}()
	target := capturePrefix + id + captureSuffix
	for role := 0; role <= 1; role++ {
		v, ok := p.read(role)
		if !ok {
			p.report.Step = "read_failed"
			return
		}
		if role == 1 && assignedCapture(v, id) {
			continue
		}
		if v != "" || !p.allow() {
			p.report.Step = "cancelled"
			return
		}
		attempted = true
		if !p.set(role, target) {
			p.report.Step = "write_failed"
			return
		}
		p.report.Writes++
		v, ok = p.read(role)
		if !ok || !assignedCapture(v, id) {
			p.report.Step = "unconfirmed"
			return
		}
	}
	p.report.Step = "applied"
	p.hold(5 * time.Second)
}

func (p *policyCycle) recover() {
	if _, err := os.Lstat(p.record); os.IsNotExist(err) {
		p.report.Step = "clean"
		return
	}
	id, ok := p.pending()
	if !ok {
		p.report.Step = "restore_pending"
		return
	}
	p.report.Step = "recovered"
	p.restore(id)
}

func (r *policyReport) observe(phase uint32) {
	switch phase {
	case discordRestartReturn:
		r.First = true
	case discordRestartVerify:
		r.First = true
		r.Second = true
	case discordRestartReady:
		r.First = true
		r.Second = true
		r.Ready = true
	}
}
func (r *policyReport) finish() {
	if r.Step != "applied" || !r.Restored {
		return
	}
	switch {
	case r.Ready:
		r.Step = "ready"
	case r.Second:
		r.Step = "not_ready"
	case r.First:
		r.Step = "one_restart"
	default:
		r.Step = "no_restart"
	}
}
