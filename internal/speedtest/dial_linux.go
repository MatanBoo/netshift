//go:build linux

package speedtest

import (
	"context"
	"net"
	"syscall"

	"golang.org/x/sys/unix"
)

// DefaultDial binds the socket to iface with SO_BINDTODEVICE.
func DefaultDial(ctx context.Context, iface, network, address string) (net.Conn, error) {
	d := net.Dialer{
		Control: func(network, address string, c syscall.RawConn) error {
			var sockErr error
			if err := c.Control(func(fd uintptr) {
				sockErr = unix.BindToDevice(int(fd), iface)
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	return d.DialContext(ctx, network, address)
}
