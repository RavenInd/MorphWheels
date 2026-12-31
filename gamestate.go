package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

const gsiTTL = 4 * time.Second
const gsiFile = "gamestate_integration_gachiduo.cfg"

type matchGate struct {
	token, problem string
	latest         atomic.Pointer[matchSample]
}
type matchSample struct {
	playableSince time.Time // local receipt time, diagnostics only
	at            time.Time
	playable      bool
	stamp         int64 // provider time, with one-second precision
	cycle         uint64
}

func (g *matchGate) cycle() uint64 {
	if v := g.latest.Load(); v != nil {
		return v.cycle
	}
	return 0
}

// Process boundaries are serialized by the platform's game monitor. In-flight HTTP
// requests retain their original cycle. GSI has no PID, so a packet dated
// within the boundary second cannot safely re-enable the new game.
func (g *matchGate) reset(now time.Time) {
	g.latest.Store(&matchSample{stamp: now.Unix(), cycle: g.cycle() + 1})
}

func (g *matchGate) record(cycle uint64, stamp int64, playable bool, now time.Time) {
	// Preserve the monotonic clock for expiry. A future timestamp within
	// the tolerated skew must never grant extra time.
	at := now
	if age := now.Sub(time.Unix(stamp, 0)); age > 0 {
		at = now.Add(-age)
	}
	next := &matchSample{at: at, playable: playable, stamp: stamp, cycle: cycle}
	for {
		prev := g.latest.Load()
		if prev != nil {
			// A denial wins ties in either arrival order. Replays cannot
			// refresh the deadline or undo a newer denial.
			if prev.cycle != cycle || prev.stamp > stamp || (prev.stamp == stamp && (!prev.playable || playable)) {
				return
			}
		}
		if playable {
			next.playableSince = now
			if prev != nil && prev.playable && !prev.playableSince.IsZero() && now.Sub(prev.at) < gsiTTL {
				next.playableSince = prev.playableSince
			}
		}
		if g.latest.CompareAndSwap(prev, next) {
			return
		}
	}
}

type gameEvent struct {
	Auth     struct{ Token string }
	Provider struct {
		AppID     int
		Timestamp int64
	}
	Map struct {
		State string `json:"game_state"`
	}
	Player struct {
		Activity string
		Team     string `json:"team_name"`
	}
	Hero struct{ ID int }
}

func (g *matchGate) receive(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("Origin") != "" || g == nil || g.token == "" {
		http.Error(w, "Forbidden", 403)
		return
	}
	cycle := g.cycle()
	data, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 512<<10))
	if e != nil {
		http.Error(w, "Bad body", 400)
		return
	}
	var msg gameEvent
	e = json.Unmarshal(data, &msg)
	if subtle.ConstantTimeCompare([]byte(msg.Auth.Token), []byte(g.token)) != 1 {
		http.Error(w, "Forbidden", 403)
		return
	}
	now := time.Now()
	age := now.Unix() - msg.Provider.Timestamp
	if e != nil || msg.Provider.AppID != 570 || age < -2 || age >= int64(gsiTTL/time.Second) {
		// Invalid authenticated traffic must not discard the ordering barrier.
		if e != nil || msg.Provider.AppID != 570 || age < -2 {
			g.record(cycle, now.Unix(), false, now)
		}
		http.Error(w, "Invalid event", 400)
		return
	}
	// Practice sessions need no match ID. Spectators get nested teams, not a local player.
	onMap := msg.Map.State == "DOTA_GAMERULES_STATE_PRE_GAME" || msg.Map.State == "DOTA_GAMERULES_STATE_GAME_IN_PROGRESS"
	active := onMap && msg.Player.Activity == "playing" && (msg.Player.Team == "radiant" || msg.Player.Team == "dire") && msg.Hero.ID > 0
	g.record(cycle, msg.Provider.Timestamp, active, now)
	w.WriteHeader(http.StatusOK)
}
func (s *Studio) matchStatus() string {
	if s.gate == nil {
		return ""
	}
	if s.gate.problem != "" {
		return s.gate.problem
	}
	if !s.game.Load() {
		return "Ожидание игры"
	}
	v := s.gate.latest.Load()
	if v == nil || time.Since(v.at) >= gsiTTL {
		return "Нет данных GSI"
	}
	if !v.playable {
		return "Вне матча"
	}
	return "На карте"
}
func (s *Studio) matchAllowed() bool {
	if s.gate == nil {
		return true
	} // Linux and isolated web editor
	v := s.gate.latest.Load()
	return s.game.Load() && v != nil && v.playable && time.Since(v.at) < gsiTTL
}

func gsiConfig(token string) string {
	return fmt.Sprintf(`"GachiDuo v1"
{
    "uri" "http://127.0.0.1:47381/gsi"
    "timeout" "2.0"
    "buffer" "0.1"
    "throttle" "0.2"
    "heartbeat" "1.0"
    "auth" { "token" "%s" }
    "data"
    {
        "provider" "1"
        "map" "1"
        "player" "1"
        "hero" "1"
    }
}
`, token)
}

var libraryEntry = regexp.MustCompile(`(?im)^\s*"path"\s+"([^"\r\n]+)"`)

func dotaConfigDir(roots []string) (string, error) {
	var found string
	for _, steam := range roots {
		libs := []string{steam}
		b, _ := os.ReadFile(filepath.Join(steam, "steamapps", "libraryfolders.vdf"))
		for _, m := range libraryEntry.FindAllSubmatch(b, -1) {
			p := strings.ReplaceAll(string(m[1]), `\\`, `\`)
			if filepath.IsAbs(p) && !strings.HasPrefix(p, `\\`) && !strings.HasPrefix(p, "//") {
				libs = append(libs, p)
			}
		}
		for _, lib := range libs {
			game := filepath.Join(lib, "steamapps", "common", "dota 2 beta", "game")
			if st, err := os.Stat(filepath.Join(game, "bin", "win64", "dota2.exe")); err != nil || !st.Mode().IsRegular() {
				if st, e := os.Stat(filepath.Join(game, "bin", "linuxsteamrt64", "dota2")); e != nil || !st.Mode().IsRegular() {
					continue
				}
			}
			cfg := filepath.Join(game, "dota", "cfg")
			if st, err := os.Stat(cfg); err != nil || !st.IsDir() {
				continue
			}
			if found != "" && !strings.EqualFold(found, cfg) {
				if old, e := os.Stat(found); e == nil {
					if fresh, e := os.Stat(cfg); e == nil && os.SameFile(old, fresh) {
						continue
					}
				}
				return "", errors.New("Найдено несколько установок Dota 2")
			}
			found = cfg
		}
	}
	if found == "" {
		return "", errors.New("Папка Dota 2 не найдена")
	}
	return filepath.Join(found, "gamestate_integration"), nil
}
func setupGSI(roots []string, remove bool) (string, error) {
	dir, e := dotaConfigDir(roots)
	if e != nil {
		return "", e
	}
	path := filepath.Join(dir, gsiFile)
	if st, err := os.Lstat(path); err == nil {
		if st.Mode().IsRegular() && st.Size() < 4096 {
			b, err := os.ReadFile(path)
			if err != nil {
				return "", err
			}
			m := regexp.MustCompile(`"token" "([a-f0-9]{48})"`).FindSubmatch(b)
			if m != nil && string(b) == gsiConfig(string(m[1])) {
				if remove {
					return "", os.Remove(path)
				}
				return string(m[1]), nil
			}
		}
		return "", errors.New("Изменённый файл GSI сохранён без перезаписи")
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if remove {
		return "", nil
	}
	key := make([]byte, 24)
	if _, e := rand.Read(key); e != nil {
		return "", e
	}
	token := hex.EncodeToString(key)
	if e := os.MkdirAll(dir, 0755); e != nil {
		return "", e
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "", e
	}
	_, err := f.WriteString(gsiConfig(token))
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return token, nil
}
