// Package hyprland encodes validated legacy and Lua shortcuts and checks
// compositor acknowledgements. It does not choose windows or PTT timing.
package hyprland

import (
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var hyprAddress = regexp.MustCompile(`^0x[0-9a-fA-F]{1,16}$`)
var hyprToken = regexp.MustCompile(`^([A-Za-z0-9_]{1,16}|mouse:27[56])$`)

func KeyState(lua bool, key, state, addr string) string {
	if !hyprAddress.MatchString(addr) || !hyprToken.MatchString(key) || (state != "down" && state != "up") {
		return ""
	}
	if lua {
		return fmt.Sprintf("hl.dsp.send_key_state({ mods = \"\", key = %q, state = %q, window = %q })", key, state, "address:"+addr)
	}
	return "sendkeystate ," + key + "," + state + ",address:" + addr
}
func Shortcut(lua bool, mods, key, addr string) string {
	if !hyprAddress.MatchString(addr) || (!hyprToken.MatchString(key) && key != "code:55") || (mods != "" && mods != "SHIFT" && mods != "CTRL") {
		return ""
	}
	if lua {
		return fmt.Sprintf("hl.dsp.send_shortcut({ mods = %q, key = %q, window = %q })", mods, key, "address:"+addr)
	}
	return "sendshortcut " + mods + "," + key + ",address:" + addr
}
func Dispatch(dir, command string) error {
	if command == "" {
		return errors.New("Invalid shortcut")
	}
	conn, e := net.DialTimeout("unix", filepath.Join(dir, ".socket.sock"), 150*time.Millisecond)
	if e != nil {
		return e
	}
	defer conn.Close()
	return exchange(conn, command)
}

func exchange(conn net.Conn, command string) error {
	if err := conn.SetDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
		return err
	}
	if _, e := io.WriteString(conn, "/dispatch "+command); e != nil {
		return e
	}
	var b [128]byte
	n, e := conn.Read(b[:])
	if (e != nil && e != io.EOF) || strings.TrimSpace(string(b[:n])) != "ok" {
		return errors.New("Hyprland не подтвердил действие. Проверь поддержку sendkeystate")
	}
	return nil
}
