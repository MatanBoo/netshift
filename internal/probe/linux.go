//go:build linux

package probe

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/MatanBoo/netshift/internal/route"
	"github.com/vishvananda/netlink"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/sys/unix"
)

// LinuxChecker inspects links through netlink.
type LinuxChecker struct{}

func (LinuxChecker) Inspect(iface, configuredGateway string) (LinkStatus, error) {
	st := LinkStatus{Name: iface}
	link, err := route.LinkByName(iface)
	if err != nil {
		return st, nil
	}
	st.Exists = true
	attrs := link.Attrs()
	st.LinkUp = attrs.Flags&net.FlagUp != 0 && (attrs.OperState == netlink.OperUp || attrs.OperState == netlink.OperUnknown)

	addrs, err := route.AddrList(link, netlink.FAMILY_V4)
	if err != nil {
		return st, fmt.Errorf("list addresses on %s: %w", iface, err)
	}
	for _, a := range addrs {
		if a.IP == nil || a.IP.IsLoopback() || a.IP.To4() == nil {
			continue
		}
		st.Address = a.IP.To4()
		st.Mask = append(net.IPMask(nil), a.Mask...)
		st.HasIP = true
		break
	}

	if gw := net.ParseIP(configuredGateway); gw != nil {
		st.Gateway = gw.To4()
		st.HasGW = st.Gateway != nil
		if st.HasGW {
			route.RememberGateway(iface, st.Gateway)
		}
		return st, nil
	}

	// Dump the main table instead of route.RouteList(link): ECMP defaults have
	// LinkIndex 0, so a per-link OIF filter hides every multipath nexthop.
	if gw := route.LookupDefaultGateway(attrs.Index); gw != nil {
		st.Gateway = gw.To4()
		st.HasGW = true
		route.RememberGateway(iface, st.Gateway)
		return st, nil
	}
	if st.LinkUp && st.HasIP {
		if gw := route.CachedGateway(iface); gw != nil {
			st.Gateway = gw.To4()
			st.HasGW = true
		}
		return st, nil
	}
	route.ForgetGateway(iface)
	return st, nil
}

// LinuxProber binds TCP/ICMP probes to a specific interface and source IP.
// SO_BINDTODEVICE keeps health checks on the physical WAN even when a
// full-tunnel VPN installs 0.0.0.0/1 + 128.0.0.0/1 or policy-routing rules.
type LinuxProber struct {
	UseTCP   bool
	UseICMP  bool
	TCPPorts []int
	seq      atomic.Uint32
}

func NewLinuxProber(useTCP, useICMP bool, tcpPorts []int) *LinuxProber {
	return &LinuxProber{UseTCP: useTCP, UseICMP: useICMP, TCPPorts: tcpPorts}
}

func (p *LinuxProber) Probe(ctx context.Context, iface string, src net.IP, target string, timeout time.Duration) TargetResult {
	res := TargetResult{Target: target}
	if ctx == nil {
		ctx = context.Background()
	}
	if src == nil || src.To4() == nil {
		res.Err = fmt.Errorf("no IPv4 source address on %s", iface)
		return res
	}
	if strings.TrimSpace(iface) == "" {
		res.Err = fmt.Errorf("probe interface is required so checks stay off the VPN tunnel")
		return res
	}
	dst := net.ParseIP(target)
	if dst == nil || dst.To4() == nil {
		res.Err = fmt.Errorf("invalid probe target %q", target)
		return res
	}

	deadline := time.Now().Add(timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}

	if p.UseTCP {
		for _, port := range p.TCPPorts {
			lat, err := tcpProbe(ctx, iface, src, dst, port, time.Until(deadline))
			if err == nil {
				res.Success = true
				res.Latency = lat
				res.Method = "tcp"
				return res
			}
			res.Err = err
		}
	}
	if p.UseICMP && time.Now().Before(deadline) {
		seq := int(p.seq.Add(1) & 0xffff)
		lat, err := icmpProbe(ctx, iface, src, dst, seq, time.Until(deadline))
		if err == nil {
			res.Success = true
			res.Latency = lat
			res.Method = "icmp"
			res.Err = nil
			return res
		}
		res.Err = err
	}
	return res
}

func tcpProbe(ctx context.Context, iface string, src, dst net.IP, port int, timeout time.Duration) (time.Duration, error) {
	if timeout <= 0 {
		return 0, fmt.Errorf("tcp probe timeout exhausted")
	}
	d := net.Dialer{
		Timeout:   timeout,
		LocalAddr: &net.TCPAddr{IP: src.To4()},
		Control:   bindControl(iface),
	}
	start := time.Now()
	conn, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(dst.String(), strconv.Itoa(port)))
	if err != nil {
		return 0, err
	}
	_ = conn.Close()
	return time.Since(start), nil
}

func icmpProbe(ctx context.Context, iface string, src, dst net.IP, seq int, timeout time.Duration) (time.Duration, error) {
	if timeout <= 0 {
		return 0, fmt.Errorf("icmp probe timeout exhausted")
	}
	conn, err := icmp.ListenPacket("ip4:icmp", src.To4().String())
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	if err := bindPacketConn(conn, iface); err != nil {
		return 0, err
	}
	deadline := time.Now().Add(timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	id := os.Getpid() & 0xffff
	msg := icmp.Message{
		Type: ipv4.ICMPTypeEcho,
		Code: 0,
		Body: &icmp.Echo{
			ID:   id,
			Seq:  seq,
			Data: []byte("netshift"),
		},
	}
	payload, err := msg.Marshal(nil)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	if _, err := conn.WriteTo(payload, &net.IPAddr{IP: dst.To4()}); err != nil {
		return 0, err
	}

	var buf [1500]byte
	for {
		n, peer, err := conn.ReadFrom(buf[:])
		if err != nil {
			return 0, err
		}
		parsed, err := parseICMP(buf[:n])
		if err != nil {
			continue
		}
		if parsed.Type != ipv4.ICMPTypeEchoReply {
			continue
		}
		echo, ok := parsed.Body.(*icmp.Echo)
		if !ok || echo.Seq != seq {
			continue
		}
		if ip, ok := peer.(*net.IPAddr); ok && !ip.IP.Equal(dst.To4()) && !ip.IP.Equal(dst) {
			continue
		}
		return time.Since(start), nil
	}
}

func parseICMP(b []byte) (*icmp.Message, error) {
	msg, err := icmp.ParseMessage(1, b)
	if err == nil {
		return msg, nil
	}
	if len(b) > 20 {
		return icmp.ParseMessage(1, b[20:])
	}
	return nil, err
}

func bindControl(iface string) func(network, address string, c syscall.RawConn) error {
	return func(network, address string, c syscall.RawConn) error {
		var sockErr error
		if err := c.Control(func(fd uintptr) {
			sockErr = unix.BindToDevice(int(fd), iface)
		}); err != nil {
			return err
		}
		return sockErr
	}
}

func bindPacketConn(conn *icmp.PacketConn, iface string) error {
	raw, err := packetSyscallConn(conn)
	if err != nil {
		return err
	}
	return controlBind(raw, iface)
}

func packetSyscallConn(conn *icmp.PacketConn) (syscall.RawConn, error) {
	if pc := conn.IPv4PacketConn(); pc != nil {
		if sc, ok := pc.PacketConn.(syscall.Conn); ok {
			return sc.SyscallConn()
		}
	}
	return nil, fmt.Errorf("icmp socket does not support SyscallConn")
}

func controlBind(raw syscall.RawConn, iface string) error {
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		sockErr = unix.BindToDevice(int(fd), iface)
	}); err != nil {
		return err
	}
	return sockErr
}
