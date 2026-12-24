package dhcp

import (
	"encoding/binary"
	"fmt"
	"net"
	"time"
)

const (
	bootRequest = 1
	bootReply   = 2

	dhcpDiscover = 1
	dhcpOffer    = 2
	dhcpRequest  = 3
	dhcpDecline  = 4
	dhcpACK      = 5
	dhcpNAK      = 6
	dhcpRelease  = 7

	optSubnetMask    = 1
	optRouter        = 3
	optRequestedIP   = 50
	optLeaseTime     = 51
	optMessageType   = 53
	optServerID      = 54
	optParamReqList  = 55
	optRenewalTime   = 58
	optRebindingTime = 59
	optClientID      = 61
	optEnd           = 255
	optPad           = 0

	dhcpMagicCookie = 0x63825363
	flagBroadcast   = 0x8000
	minPacketLen    = 240
)

// Lease is an IPv4 DHCP lease for one interface.
type Lease struct {
	IP         net.IP
	Mask       net.IPMask
	Gateway    net.IP
	ServerID   net.IP
	LeaseTime  time.Duration
	RenewAfter time.Duration
	AcquiredAt time.Time
}

func (l Lease) Prefix() *net.IPNet {
	if l.IP == nil {
		return nil
	}
	mask := l.Mask
	if mask == nil {
		mask = net.CIDRMask(24, 32)
	}
	return &net.IPNet{IP: l.IP.To4(), Mask: mask}
}

func (l Lease) Expired(now time.Time) bool {
	if l.LeaseTime <= 0 || l.AcquiredAt.IsZero() {
		return false
	}
	return !now.Before(l.AcquiredAt.Add(l.LeaseTime))
}

func (l Lease) RenewDue(now time.Time) bool {
	if l.AcquiredAt.IsZero() {
		return true
	}
	wait := l.RenewAfter
	if wait <= 0 {
		if l.LeaseTime > 0 {
			wait = l.LeaseTime / 2
		} else {
			wait = 30 * time.Minute
		}
	}
	return !now.Before(l.AcquiredAt.Add(wait))
}

type packet struct {
	Op      byte
	HType   byte
	HLen    byte
	XID     uint32
	Flags   uint16
	CIAddr  net.IP
	YIAddr  net.IP
	SIAddr  net.IP
	GIAddr  net.IP
	CHAddr  net.HardwareAddr
	Options map[byte][]byte
}

func newDiscover(xid uint32, mac net.HardwareAddr) packet {
	return packet{
		Op:     bootRequest,
		HType:  1,
		HLen:   byte(len(mac)),
		XID:    xid,
		Flags:  flagBroadcast,
		CHAddr: mac,
		Options: map[byte][]byte{
			optMessageType:  {dhcpDiscover},
			optParamReqList: {optSubnetMask, optRouter, optLeaseTime, optRenewalTime, optRebindingTime, optServerID},
			optClientID:     append([]byte{1}, mac...),
		},
	}
}

func newRequest(xid uint32, mac net.HardwareAddr, requested, server net.IP, ciaddr net.IP) packet {
	opts := map[byte][]byte{
		optMessageType:  {dhcpRequest},
		optParamReqList: {optSubnetMask, optRouter, optLeaseTime, optRenewalTime, optRebindingTime, optServerID},
		optClientID:     append([]byte{1}, mac...),
	}
	if requested != nil {
		opts[optRequestedIP] = requested.To4()
	}
	if server != nil {
		opts[optServerID] = server.To4()
	}
	return packet{
		Op:      bootRequest,
		HType:   1,
		HLen:    byte(len(mac)),
		XID:     xid,
		Flags:   flagBroadcast,
		CIAddr:  ciaddr,
		CHAddr:  mac,
		Options: opts,
	}
}

func (p packet) marshal() []byte {
	buf := make([]byte, minPacketLen)
	buf[0] = p.Op
	buf[1] = p.HType
	if p.HLen == 0 {
		buf[2] = 6
	} else {
		buf[2] = p.HLen
	}
	binary.BigEndian.PutUint32(buf[4:8], p.XID)
	binary.BigEndian.PutUint16(buf[10:12], p.Flags)
	copyIP(buf[12:16], p.CIAddr)
	copyIP(buf[16:20], p.YIAddr)
	copyIP(buf[20:24], p.SIAddr)
	copyIP(buf[24:28], p.GIAddr)
	copy(buf[28:44], p.CHAddr)
	binary.BigEndian.PutUint32(buf[236:240], dhcpMagicCookie)

	opts := make([]byte, 0, 64)
	preferred := []byte{optMessageType, optRequestedIP, optServerID, optParamReqList, optClientID, optSubnetMask, optRouter, optLeaseTime, optRenewalTime, optRebindingTime}
	seen := map[byte]bool{}
	writeOpt := func(code byte) {
		val, ok := p.Options[code]
		if !ok || seen[code] || code == optPad || code == optEnd {
			return
		}
		seen[code] = true
		opts = append(opts, code, byte(len(val)))
		opts = append(opts, val...)
	}
	for _, code := range preferred {
		writeOpt(code)
	}
	for code := range p.Options {
		writeOpt(code)
	}
	opts = append(opts, optEnd)
	return append(buf, opts...)
}

func parsePacket(b []byte) (packet, error) {
	if len(b) < minPacketLen {
		return packet{}, fmt.Errorf("dhcp packet too short: %d", len(b))
	}
	if binary.BigEndian.Uint32(b[236:240]) != dhcpMagicCookie {
		return packet{}, fmt.Errorf("missing dhcp magic cookie")
	}
	p := packet{
		Op:      b[0],
		HType:   b[1],
		HLen:    b[2],
		XID:     binary.BigEndian.Uint32(b[4:8]),
		Flags:   binary.BigEndian.Uint16(b[10:12]),
		CIAddr:  net.IP(append([]byte(nil), b[12:16]...)),
		YIAddr:  net.IP(append([]byte(nil), b[16:20]...)),
		SIAddr:  net.IP(append([]byte(nil), b[20:24]...)),
		GIAddr:  net.IP(append([]byte(nil), b[24:28]...)),
		CHAddr:  net.HardwareAddr(append([]byte(nil), b[28:28+int(b[2])]...)),
		Options: map[byte][]byte{},
	}
	i := 240
	for i < len(b) {
		code := b[i]
		i++
		if code == optPad {
			continue
		}
		if code == optEnd {
			break
		}
		if i >= len(b) {
			break
		}
		l := int(b[i])
		i++
		if i+l > len(b) {
			return packet{}, fmt.Errorf("truncated dhcp option %d", code)
		}
		p.Options[code] = append([]byte(nil), b[i:i+l]...)
		i += l
	}
	return p, nil
}

func (p packet) msgType() byte {
	if v := p.Options[optMessageType]; len(v) > 0 {
		return v[0]
	}
	return 0
}

func leaseFromACK(p packet, now time.Time) (Lease, error) {
	ip := p.YIAddr.To4()
	if ip == nil || ip.IsUnspecified() {
		return Lease{}, fmt.Errorf("dhcp ack missing yiaddr")
	}
	lease := Lease{
		IP:         append(net.IP(nil), ip...),
		AcquiredAt: now,
		LeaseTime:  1 * time.Hour,
		RenewAfter: 30 * time.Minute,
	}
	if mask := p.Options[optSubnetMask]; len(mask) == 4 {
		lease.Mask = net.IPMask(append([]byte(nil), mask...))
	} else {
		lease.Mask = net.CIDRMask(24, 32)
	}
	if routers := p.Options[optRouter]; len(routers) >= 4 {
		lease.Gateway = net.IP(append([]byte(nil), routers[:4]...)).To4()
	}
	if sid := p.Options[optServerID]; len(sid) == 4 {
		lease.ServerID = net.IP(append([]byte(nil), sid...)).To4()
	}
	if lt := p.Options[optLeaseTime]; len(lt) == 4 {
		sec := binary.BigEndian.Uint32(lt)
		if sec > 0 {
			lease.LeaseTime = time.Duration(sec) * time.Second
			lease.RenewAfter = lease.LeaseTime / 2
		}
	}
	if t1 := p.Options[optRenewalTime]; len(t1) == 4 {
		sec := binary.BigEndian.Uint32(t1)
		if sec > 0 {
			lease.RenewAfter = time.Duration(sec) * time.Second
		}
	}
	return lease, nil
}

func copyIP(dst []byte, ip net.IP) {
	if v := ip.To4(); v != nil {
		copy(dst, v)
	}
}

func macEqual(a, b net.HardwareAddr) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
