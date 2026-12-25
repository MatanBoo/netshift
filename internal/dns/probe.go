package dns

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"time"
)

func probeDNS(iface, server string, timeout time.Duration) bool {
	ip := net.ParseIP(server)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		iface = ""
	}
	if timeout <= 0 {
		timeout = probeTimeout
	}
	network := "udp4"
	if ip.To4() == nil {
		network = "udp6"
	}
	conn, err := dialDNS(network, iface, net.JoinHostPort(server, "53"), timeout)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	query, id, err := dnsQuery()
	if err != nil {
		return false
	}
	if _, err := conn.Write(query); err != nil {
		return false
	}
	buf := make([]byte, 512)
	n, err := conn.Read(buf)
	if err != nil || n < 12 {
		return false
	}
	return binary.BigEndian.Uint16(buf[0:2]) == id
}

func dnsQuery() ([]byte, uint16, error) {
	var idBuf [2]byte
	if _, err := rand.Read(idBuf[:]); err != nil {
		return nil, 0, err
	}
	id := binary.BigEndian.Uint16(idBuf[:])
	// Minimal A query for "." so the probe never depends on a working name.
	msg := make([]byte, 17)
	binary.BigEndian.PutUint16(msg[0:2], id)
	binary.BigEndian.PutUint16(msg[2:4], 0x0100) // recursion desired
	binary.BigEndian.PutUint16(msg[4:6], 1)      // QDCOUNT
	msg[12] = 0                                  // root label
	binary.BigEndian.PutUint16(msg[13:15], 1)    // A
	binary.BigEndian.PutUint16(msg[15:17], 1)    // IN
	return msg, id, nil
}

func dialDNS(network, iface, address string, timeout time.Duration) (net.Conn, error) {
	d := net.Dialer{Timeout: timeout, Control: bindControl(iface)}
	conn, err := d.Dial(network, address)
	if err != nil {
		return nil, fmt.Errorf("dns probe %s: %w", address, err)
	}
	return conn, nil
}
