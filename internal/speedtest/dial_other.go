//go:build !linux

package speedtest

import (
	"context"
	"net"
)

func DefaultDial(ctx context.Context, iface, network, address string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, address)
}
