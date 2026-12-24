package dhcp

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"time"
)

// Transport sends and receives DHCP payloads on one interface.
type Transport interface {
	Exchange(ctx context.Context, payload []byte, timeout time.Duration) ([]byte, error)
	Close() error
}

// Client is a minimal DHCPv4 client (DISCOVER/OFFER/REQUEST/ACK + renew).
type Client struct {
	MAC       net.HardwareAddr
	Transport Transport
	Now       func() time.Time
	Timeout   time.Duration
	Retries   int
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return 4 * time.Second
}

func (c *Client) retries() int {
	if c.Retries > 0 {
		return c.Retries
	}
	return 3
}

// Acquire runs DISCOVER/REQUEST and returns the leased IPv4 configuration.
func (c *Client) Acquire(ctx context.Context) (Lease, error) {
	if c.Transport == nil {
		return Lease{}, fmt.Errorf("dhcp transport is required")
	}
	if len(c.MAC) < 6 {
		return Lease{}, fmt.Errorf("dhcp client needs a hardware address")
	}
	var last error
	for attempt := 0; attempt < c.retries(); attempt++ {
		lease, err := c.acquireOnce(ctx)
		if err == nil {
			return lease, nil
		}
		last = err
		if ctx.Err() != nil {
			return Lease{}, ctx.Err()
		}
	}
	if last == nil {
		last = fmt.Errorf("dhcp acquire failed")
	}
	return Lease{}, last
}

// Renew requests the existing lease again.
func (c *Client) Renew(ctx context.Context, current Lease) (Lease, error) {
	if current.IP == nil {
		return c.Acquire(ctx)
	}
	xid, err := randomXID()
	if err != nil {
		return Lease{}, err
	}
	req := newRequest(xid, c.MAC, current.IP, current.ServerID, current.IP)
	ack, err := c.roundTrip(ctx, req, dhcpACK)
	if err != nil {
		return Lease{}, err
	}
	lease, err := leaseFromACK(ack, c.now())
	if err != nil {
		return Lease{}, err
	}
	if lease.Gateway == nil {
		lease.Gateway = current.Gateway
	}
	if lease.ServerID == nil {
		lease.ServerID = current.ServerID
	}
	return lease, nil
}

func (c *Client) acquireOnce(ctx context.Context) (Lease, error) {
	xid, err := randomXID()
	if err != nil {
		return Lease{}, err
	}
	offer, err := c.roundTrip(ctx, newDiscover(xid, c.MAC), dhcpOffer)
	if err != nil {
		return Lease{}, err
	}
	offered := offer.YIAddr.To4()
	if offered == nil || offered.IsUnspecified() {
		return Lease{}, fmt.Errorf("dhcp offer missing yiaddr")
	}
	var server net.IP
	if sid := offer.Options[optServerID]; len(sid) == 4 {
		server = net.IP(append([]byte(nil), sid...)).To4()
	}
	req := newRequest(xid, c.MAC, offered, server, nil)
	ack, err := c.roundTrip(ctx, req, dhcpACK)
	if err != nil {
		return Lease{}, err
	}
	return leaseFromACK(ack, c.now())
}

func (c *Client) roundTrip(ctx context.Context, req packet, want byte) (packet, error) {
	deadline := c.timeout()
	raw, err := c.Transport.Exchange(ctx, req.marshal(), deadline)
	if err != nil {
		return packet{}, err
	}
	resp, err := parsePacket(raw)
	if err != nil {
		return packet{}, err
	}
	if resp.XID != req.XID {
		return packet{}, fmt.Errorf("dhcp xid mismatch")
	}
	if !macEqual(resp.CHAddr, c.MAC) && len(resp.CHAddr) >= 6 {
		return packet{}, fmt.Errorf("dhcp chaddr mismatch")
	}
	switch resp.msgType() {
	case want:
		return resp, nil
	case dhcpNAK:
		return packet{}, fmt.Errorf("dhcp nak")
	default:
		return packet{}, fmt.Errorf("unexpected dhcp message type %d", resp.msgType())
	}
}

func randomXID() (uint32, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(b[:]), nil
}
