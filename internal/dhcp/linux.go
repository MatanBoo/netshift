//go:build linux

package dhcp

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/MatanBoo/netshift/internal/route"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// LinuxAdmin applies link and address changes through netlink.
type LinuxAdmin struct{}

func (LinuxAdmin) Inspect(iface string) (LinkView, error) {
	view := LinkView{Name: iface}
	link, err := netlink.LinkByName(iface)
	if err != nil {
		return view, nil
	}
	view.Exists = true
	attrs := link.Attrs()
	view.Up = attrs.Flags&net.FlagUp != 0 && (attrs.OperState == netlink.OperUp || attrs.OperState == netlink.OperUnknown)
	view.Carrier = linkHasCarrier(iface, view.Up)

	addrs, err := netlink.AddrList(link, netlink.FAMILY_V4)
	if err != nil {
		return view, fmt.Errorf("list addresses on %s: %w", iface, err)
	}
	for _, a := range addrs {
		if a.IP == nil || a.IP.IsLoopback() || a.IP.To4() == nil {
			continue
		}
		view.HasIPv4 = true
		view.Address = a.IP.To4().String()
		break
	}

	if gw := route.LookupDefaultGateway(link.Attrs().Index); gw != nil {
		view.HasDefaultRoute = true
		view.Gateway = gw.To4().String()
	}
	return view, nil
}

func linkHasCarrier(iface string, up bool) bool {
	data, err := os.ReadFile("/sys/class/net/" + iface + "/carrier")
	if err != nil {
		return up
	}
	return strings.TrimSpace(string(data)) == "1"
}

func (LinuxAdmin) BringUp(iface string) error {
	link, err := netlink.LinkByName(iface)
	if err != nil {
		return fmt.Errorf("lookup %s: %w", iface, err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		return fmt.Errorf("bring up %s: %w", iface, err)
	}
	return nil
}

func (LinuxAdmin) HardwareAddr(iface string) ([]byte, error) {
	ifi, err := net.InterfaceByName(iface)
	if err != nil {
		return nil, err
	}
	if len(ifi.HardwareAddr) < 6 {
		return nil, fmt.Errorf("%s has no hardware address", iface)
	}
	return append([]byte(nil), ifi.HardwareAddr...), nil
}

func (LinuxAdmin) ApplyLease(iface, primary string, lease Lease, metric int) error {
	if err := CanManage(iface, primary); err != nil {
		return err
	}
	if lease.IP == nil || lease.IP.To4() == nil {
		return fmt.Errorf("lease is missing an IPv4 address")
	}
	link, err := netlink.LinkByName(iface)
	if err != nil {
		return fmt.Errorf("lookup %s: %w", iface, err)
	}
	mask := lease.Mask
	if mask == nil {
		mask = net.CIDRMask(24, 32)
	}
	addr := &netlink.Addr{IPNet: &net.IPNet{IP: lease.IP.To4(), Mask: mask}}
	if err := netlink.AddrReplace(link, addr); err != nil {
		return fmt.Errorf("apply address on %s: %w", iface, err)
	}
	if lease.Gateway == nil || lease.Gateway.To4() == nil {
		return nil
	}

	view, err := LinuxAdmin{}.Inspect(iface)
	if err != nil {
		return err
	}
	route.RememberGateway(iface, lease.Gateway)
	if view.HasDefaultRoute {
		if route.GatewayChanged(view.Gateway, lease.Gateway) {
			return route.RefreshLinkGateway(iface, lease.Gateway)
		}
		// Leave the existing default-route metric to the failover reconciler.
		return nil
	}
	if metric <= 0 {
		metric = SafeBackupMetric(100, 500)
	}
	route := netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       &net.IPNet{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)},
		Gw:        lease.Gateway.To4(),
		Priority:  metric,
	}
	if err := netlink.RouteReplace(&route); err != nil {
		return fmt.Errorf("install backup default route on %s metric %d: %w", iface, metric, err)
	}
	return nil
}

// LinuxDialer opens a UDP DHCPv4 socket bound to one interface.
type LinuxDialer struct{}

func (LinuxDialer) Dial(iface string) (Transport, error) {
	lc := net.ListenConfig{
		Control: func(network, address string, c syscall.RawConn) error {
			var sockErr error
			if err := c.Control(func(fd uintptr) {
				sockErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEADDR, 1)
				if sockErr != nil {
					return
				}
				sockErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_BROADCAST, 1)
				if sockErr != nil {
					return
				}
				sockErr = unix.BindToDevice(int(fd), iface)
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	pc, err := lc.ListenPacket(context.Background(), "udp4", ":68")
	if err != nil {
		return nil, fmt.Errorf("bind dhcp socket on %s: %w", iface, err)
	}
	return &udpTransport{conn: pc, iface: iface}, nil
}

type udpTransport struct {
	conn  net.PacketConn
	iface string
}

func (u *udpTransport) Exchange(ctx context.Context, payload []byte, timeout time.Duration) ([]byte, error) {
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	deadline := time.Now().Add(timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = u.conn.SetDeadline(deadline)

	dst := &net.UDPAddr{IP: net.IPv4bcast, Port: 67}
	if _, err := u.conn.WriteTo(payload, dst); err != nil {
		return nil, fmt.Errorf("send dhcp on %s: %w", u.iface, err)
	}

	req, err := parsePacket(payload)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, 1500)
	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		n, _, err := u.conn.ReadFrom(buf)
		if err != nil {
			return nil, fmt.Errorf("recv dhcp on %s: %w", u.iface, err)
		}
		resp, err := parsePacket(buf[:n])
		if err != nil {
			continue
		}
		if resp.XID != req.XID {
			continue
		}
		out := make([]byte, n)
		copy(out, buf[:n])
		return out, nil
	}
}

func (u *udpTransport) Close() error {
	if u.conn == nil {
		return nil
	}
	return u.conn.Close()
}

// NewLinuxMaintainer returns a production Auto-DHCP maintainer.
func NewLinuxMaintainer() *Maintainer {
	return &Maintainer{
		Admin:  LinuxAdmin{},
		Dialer: LinuxDialer{},
	}
}
