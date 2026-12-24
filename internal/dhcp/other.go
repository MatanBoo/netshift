//go:build !linux

package dhcp

import "fmt"

// LinuxAdmin is unavailable off Linux.
type LinuxAdmin struct{}

func (LinuxAdmin) Inspect(iface string) (LinkView, error) {
	return LinkView{Name: iface}, fmt.Errorf("auto-dhcp is supported on Linux only")
}
func (LinuxAdmin) BringUp(iface string) error {
	return fmt.Errorf("auto-dhcp is supported on Linux only")
}
func (LinuxAdmin) HardwareAddr(iface string) ([]byte, error) {
	return nil, fmt.Errorf("auto-dhcp is supported on Linux only")
}
func (LinuxAdmin) ApplyLease(iface, primary string, lease Lease, metric int) error {
	return fmt.Errorf("auto-dhcp is supported on Linux only")
}

type LinuxDialer struct{}

func (LinuxDialer) Dial(iface string) (Transport, error) {
	return nil, fmt.Errorf("auto-dhcp is supported on Linux only")
}
