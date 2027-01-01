package dhcp

import (
	"context"
	"encoding/binary"
	"net"
	"sync"
	"testing"
	"time"
)

func TestPacketRoundTripAndLeaseParse(t *testing.T) {
	mac := net.HardwareAddr{0xda, 0x0c, 0x75, 0x73, 0xd8, 0x07}
	disc := newDiscover(0xAABBCCDD, mac)
	raw := disc.marshal()
	parsed, err := parsePacket(raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.XID != 0xAABBCCDD || parsed.msgType() != dhcpDiscover {
		t.Fatalf("parsed=%+v", parsed)
	}

	ack := packet{
		Op:     bootReply,
		HType:  1,
		HLen:   6,
		XID:    0xAABBCCDD,
		YIAddr: net.IPv4(192, 168, 42, 18),
		CHAddr: mac,
		Options: map[byte][]byte{
			optMessageType: {dhcpACK},
			optSubnetMask:  {255, 255, 255, 0},
			optRouter:      {192, 168, 42, 129},
			optServerID:    {192, 168, 42, 129},
			optLeaseTime:   u32(3600),
			optRenewalTime: u32(1800),
		},
	}
	now := time.Unix(1_700_000_000, 0)
	lease, err := leaseFromACK(mustParse(t, ack.marshal()), now)
	if err != nil {
		t.Fatal(err)
	}
	if lease.IP.String() != "192.168.42.18" {
		t.Fatalf("ip=%s", lease.IP)
	}
	if lease.Gateway.String() != "192.168.42.129" {
		t.Fatalf("gw=%s", lease.Gateway)
	}
	if lease.LeaseTime != time.Hour || lease.RenewAfter != 30*time.Minute {
		t.Fatalf("timings lease=%s renew=%s", lease.LeaseTime, lease.RenewAfter)
	}
	if !lease.RenewDue(now.Add(31 * time.Minute)) {
		t.Fatal("expected renew due")
	}
	if lease.Expired(now.Add(30 * time.Minute)) {
		t.Fatal("lease should still be valid at T1")
	}
}

func TestClientAcquireAndRenew(t *testing.T) {
	mac := net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x01}
	tr := &scriptedTransport{mac: mac}
	c := &Client{MAC: mac, Transport: tr, Timeout: time.Second, Retries: 1, Now: func() time.Time { return time.Unix(100, 0) }}
	lease, err := c.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if lease.IP.String() != "192.168.42.18" || lease.Gateway.String() != "192.168.42.129" {
		t.Fatalf("lease=%+v", lease)
	}
	renewed, err := c.Renew(context.Background(), lease)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.IP.String() != "192.168.42.18" {
		t.Fatalf("renewed=%+v", renewed)
	}
}

func TestSafetyNeverTouchesPrimaryOrConfiguredBackup(t *testing.T) {
	if err := CanManage("eth0", "eth0"); err == nil {
		t.Fatal("expected primary to be refused")
	}
	if err := CanManage("lo", "eth0"); err == nil {
		t.Fatal("expected lo to be refused")
	}
	if err := CanManage("tailscale0", "eth0"); err == nil {
		t.Fatal("expected tailscale to be refused")
	}
	if err := CanManage("docker0", "eth0"); err == nil {
		t.Fatal("expected docker to be refused")
	}
	if err := CanManage("usb0", "eth0"); err != nil {
		t.Fatal(err)
	}

	configured := LinkView{Name: "usb0", Exists: true, Up: true, HasIPv4: true, HasDefaultRoute: true}
	if !AlreadyConfigured(configured) {
		t.Fatal("expected configured backup to be left alone")
	}
	if NeedsBringUp(configured) {
		t.Fatal("configured backup should not need bring-up")
	}
	down := LinkView{Name: "usb0", Exists: true, Up: false}
	if !NeedsBringUp(down) {
		t.Fatal("down backup should need bring-up")
	}

	if got := SafeBackupMetric(100, 500); got != 500 {
		t.Fatalf("metric=%d", got)
	}
	if got := SafeBackupMetric(100, 50); got <= 100 {
		t.Fatalf("backup metric %d must stay strictly higher than primary", got)
	}
}

func TestMaintainerSkipsConfiguredBackupAndStops(t *testing.T) {
	admin := &fakeAdmin{
		view: LinkView{Name: "usb0", Exists: true, Up: true, Carrier: true, HasIPv4: true, HasDefaultRoute: true, Address: "192.168.42.18", Gateway: "192.168.42.129"},
		mac:  []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x01},
	}
	m := &Maintainer{Admin: admin, Dialer: &fakeDialer{}}
	m.Ensure("usb0", "eth0", 500)
	time.Sleep(50 * time.Millisecond)
	m.Stop()
	if admin.bringUps != 0 || admin.applies != 0 {
		t.Fatalf("configured backup was disturbed: bringUps=%d applies=%d", admin.bringUps, admin.applies)
	}
	if m.Managed() {
		t.Fatal("should not claim a lease managed by another client")
	}
}

func TestMaintainerSkipsOSManagedInterface(t *testing.T) {
	admin := &fakeAdmin{
		view: LinkView{Name: "usb0", Exists: true, Up: false},
		mac:  []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x01},
	}
	m := &Maintainer{Admin: admin, Dialer: &fakeDialer{}}
	m.SetManagedByOS(func(iface string) bool { return iface == "usb0" })
	m.Ensure("usb0", "eth0", 500)
	time.Sleep(50 * time.Millisecond)
	m.Stop()
	if admin.bringUpCount() != 0 || admin.applyCount() != 0 {
		t.Fatalf("os-managed backup was disturbed: bringUps=%d applies=%d", admin.bringUpCount(), admin.applyCount())
	}
}

func TestMaintainerBringsUpAndAppliesHighMetricRoute(t *testing.T) {
	admin := &fakeAdmin{
		view: LinkView{Name: "enxda0c7573d807", Exists: true, Up: false, Carrier: true},
		mac:  []byte{0xda, 0x0c, 0x75, 0x73, 0xd8, 0x07},
	}
	dialer := &fakeDialer{mac: net.HardwareAddr(admin.mac)}
	m := &Maintainer{Admin: admin, Dialer: dialer}
	m.Ensure("enxda0c7573d807", "eth0", 500)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if admin.applyCount() == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	m.Stop()
	if admin.bringUpCount() == 0 {
		t.Fatal("expected link bring-up")
	}
	if admin.applyCount() != 1 {
		t.Fatalf("applies=%d", admin.applyCount())
	}
	if admin.lastMetric != 500 {
		t.Fatalf("metric=%d", admin.lastMetric)
	}
	if admin.lastPrimary != "eth0" || admin.lastIface == "eth0" {
		t.Fatalf("applied to wrong iface %s primary %s", admin.lastIface, admin.lastPrimary)
	}
}

func TestMaintainerSkipsNoCarrierEvenIfAdminUp(t *testing.T) {
	admin := &fakeAdmin{
		view: LinkView{Name: "enp2s0", Exists: true, Up: true, Carrier: false},
		mac:  []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x02},
	}
	m := &Maintainer{Admin: admin, Dialer: &fakeDialer{mac: net.HardwareAddr(admin.mac)}}
	m.Ensure("enp2s0", "wlp3s0", 500)
	time.Sleep(50 * time.Millisecond)
	m.Stop()
	if admin.bringUpCount() != 0 || admin.applyCount() != 0 {
		t.Fatalf("cable-less NIC was disturbed: bringUps=%d applies=%d", admin.bringUpCount(), admin.applyCount())
	}
}

func TestMaintainerRefusesPrimary(t *testing.T) {
	admin := &fakeAdmin{view: LinkView{Name: "eth0", Exists: true, Up: false}}
	m := &Maintainer{Admin: admin, Dialer: &fakeDialer{}}
	m.Ensure("eth0", "eth0", 500)
	time.Sleep(40 * time.Millisecond)
	m.Stop()
	if admin.bringUpCount() != 0 || admin.applyCount() != 0 {
		t.Fatal("primary interface was touched")
	}
}

type fakeAdmin struct {
	mu          sync.Mutex
	view        LinkView
	mac         []byte
	bringUps    int
	applies     int
	lastMetric  int
	lastIface   string
	lastPrimary string
}

func (f *fakeAdmin) Inspect(iface string) (LinkView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v := f.view
	v.Name = iface
	return v, nil
}
func (f *fakeAdmin) BringUp(iface string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bringUps++
	f.view.Up = true
	f.view.Exists = true
	return nil
}
func (f *fakeAdmin) HardwareAddr(iface string) ([]byte, error) {
	return append([]byte(nil), f.mac...), nil
}
func (f *fakeAdmin) ApplyLease(iface, primary string, lease Lease, metric int) error {
	if err := CanManage(iface, primary); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.applies++
	f.lastMetric = metric
	f.lastIface = iface
	f.lastPrimary = primary
	f.view.HasIPv4 = true
	f.view.HasDefaultRoute = true
	f.view.Address = lease.IP.String()
	if lease.Gateway != nil {
		f.view.Gateway = lease.Gateway.String()
	}
	return nil
}
func (f *fakeAdmin) applyCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.applies
}
func (f *fakeAdmin) bringUpCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bringUps
}

type fakeDialer struct {
	mac net.HardwareAddr
}

func (f *fakeDialer) Dial(iface string) (Transport, error) {
	mac := f.mac
	if len(mac) == 0 {
		mac = net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x01}
	}
	return &scriptedTransport{mac: mac}, nil
}

type scriptedTransport struct {
	mac net.HardwareAddr
}

func (s *scriptedTransport) Exchange(ctx context.Context, payload []byte, timeout time.Duration) ([]byte, error) {
	req, err := parsePacket(payload)
	if err != nil {
		return nil, err
	}
	msg := byte(dhcpOffer)
	if req.msgType() == dhcpRequest {
		msg = dhcpACK
	}
	resp := packet{
		Op:     bootReply,
		HType:  1,
		HLen:   6,
		XID:    req.XID,
		YIAddr: net.IPv4(192, 168, 42, 18),
		CHAddr: s.mac,
		Options: map[byte][]byte{
			optMessageType: {msg},
			optSubnetMask:  {255, 255, 255, 0},
			optRouter:      {192, 168, 42, 129},
			optServerID:    {192, 168, 42, 129},
			optLeaseTime:   u32(3600),
		},
	}
	return resp.marshal(), nil
}
func (s *scriptedTransport) Close() error { return nil }

func mustParse(t *testing.T, b []byte) packet {
	t.Helper()
	p, err := parsePacket(b)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func u32(v uint32) []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, v)
	return b
}
