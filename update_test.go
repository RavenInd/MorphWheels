package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpdatePlan(t *testing.T) {
	src, local := t.TempDir(), t.TempDir()
	dest := filepath.Join(local, "MorphWheels", version)
	if plan, err := planUpdate(src, dest); err != nil || plan.installed {
		t.Fatal("fresh install requested shutdown", plan, err)
	}
	for _, name := range assets {
		if err := os.WriteFile(filepath.Join(src, name), []byte("fixture "+name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := installBundle(src, local); err != nil {
		t.Fatal(err)
	}
	if plan, err := planUpdate(src, dest); err != nil || !plan.installed || plan.replace != "" {
		t.Fatal("repair", plan, err)
	}
	if err := os.WriteFile(filepath.Join(dest, "MorphWheels.exe"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if plan, err := planUpdate(src, dest); err == nil || plan.installed {
		t.Fatal("unknown bundle authorized shutdown")
	}
}

func TestUpdateExit(t *testing.T) {
	yes := func() bool { return true }
	no := func() bool { return false }
	unexpected := func() { t.Fatal("unexpected legacy request") }
	if err := waitForUpdateExit(updatePlan{}, no, no, unexpected, 0, 0); err != nil {
		t.Fatal(err)
	}
	for _, digest := range []string{d11Digest, d12Digest, d13Digest, ""} {
		p := updatePlan{installed: true, replace: digest}
		if err := waitForUpdateExit(p, no, no, unexpected, time.Second, 0); err == nil {
			t.Fatal("game is open")
		}
		active := []bool{true, true, false, true, false, false}
		attempts := 0
		err := waitForUpdateExit(p, yes, func() bool {
			v := active[0]
			active = active[1:]
			return !v
		}, func() { attempts++ }, time.Second, 0)
		want := 0
		if digest == d11Digest || digest == d12Digest {
			want = 3
		}
		if err != nil || len(active) != 0 || attempts != want {
			t.Fatal(digest, err, len(active), attempts)
		}
		if err = waitForUpdateExit(p, yes, no, func() {}, 0, 0); err == nil {
			t.Fatal("busy client allowed file replacement")
		}
		calls := 0
		err = waitForUpdateExit(p, func() bool { calls++; return calls == 1 }, yes, unexpected, time.Second, 0)
		if err == nil || calls != 2 {
			t.Fatal("game started during exit")
		}
	}
}

// Exercise D13's existing shutdown path while D14 waits for the listener,
// the WebView host and the audio helper to finish in separate steps.
func TestUpdateOpenD13(t *testing.T) {
	closed := make(chan struct{})
	s := &Studio{exit: func() { close(closed) }}
	s.configuring.Store(true)
	polls, tails := 0, 0
	err := waitForUpdateExit(updatePlan{installed: true, replace: d13Digest}, func() bool { return true }, func() bool {
		polls++
		s.exitForRemoval(0, true, true)
		if polls == 1 {
			if s.stopping.Load() {
				t.Fatal("ignored microphone configuration")
			}
			s.configuring.Store(false)
		}
		select {
		case <-closed:
			tails++
			return tails > 2
		default:
			return false
		}
	}, func() { t.Fatal("D13 received a legacy close") }, 3*time.Second, 5*time.Millisecond)
	if err != nil || !s.stopping.Load() || tails != 4 {
		t.Fatal(err, tails)
	}
}

func TestUpdateLaunchGate(t *testing.T) {
	raw, err := os.ReadFile("installer/setup.nsi")
	if err != nil {
		t.Fatal(err)
	}
	nsis := string(raw)
	_, section, ok := strings.Cut(nsis, "Section \"-Setup\"")
	if !ok {
		t.Fatal("setup section missing")
	}
	section, _, _ = strings.Cut(section, "SectionEnd")
	seq := []string{"MorphWheels.Updating.${VER}", "-wizard=prepare", "WriteUninstaller", "-wizard=$Link", "  done:", "Call ReleaseUpdate"}
	rest := section
	for _, part := range seq {
		_, rest, ok = strings.Cut(rest, part)
		if !ok {
			t.Fatal("missing launch guard or invalid setup order", part)
		}
	}
	lines := strings.Split(section, "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "Abort") && !strings.Contains(line, "Не удалось приостановить") && strings.TrimSpace(lines[i-1]) != "Call ReleaseUpdate" {
			t.Fatal("installer failure leaves new launches blocked", line)
		}
	}
}
