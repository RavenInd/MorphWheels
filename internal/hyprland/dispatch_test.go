package hyprland

import (
	"io"
	"net"
	"testing"
)

func TestDispatchProtocol(t *testing.T) {
	for _, tc := range []struct {
		cmd, request, response string
		ok                     bool
	}{
		{"hl.dsp.no_op()", "/dispatch hl.dsp.no_op()", "ok", true},
		{KeyState(true, "F7", "up", "0x123"), `/dispatch hl.dsp.send_key_state({ mods = "", key = "F7", state = "up", window = "address:0x123" })`, "ok\n", true},
		{Shortcut(false, "CTRL", "code:55", "0xab"), "/dispatch sendshortcut CTRL,code:55,address:0xab", "error: invalid", false},
	} {
		c, peer := net.Pipe()
		got := make(chan string, 1)
		go func() {
			defer peer.Close()
			b := make([]byte, 512)
			n, _ := peer.Read(b)
			got <- string(b[:n])
			_, _ = io.WriteString(peer, tc.response)
		}()
		err := exchange(c, tc.cmd)
		c.Close()
		if req := <-got; req != tc.request || (err == nil) != tc.ok {
			t.Fatalf("%q: %v", req, err)
		}
	}
}
