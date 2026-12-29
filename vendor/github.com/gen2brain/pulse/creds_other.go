//go:build !linux

package pulse

import "net"

func writeWithCredentials(c net.Conn, b []byte) error {
	_, err := c.Write(b)

	return err
}
