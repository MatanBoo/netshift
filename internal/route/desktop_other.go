//go:build !linux

package route

import "net"

// SavedDefault is a default route the daemon must be able to put back.
type SavedDefault struct {
	Iface    string
	Gateway  net.IP
	Metric   int
	Protocol int
}

func ListSavedDefaults() []SavedDefault { return nil }

func InstallDesktopDefault(string, net.IP, int) error { return nil }

func DeleteDesktopDefault(string, net.IP, int) error { return nil }

func RaiseDefaultMetric(string, net.IP, int) error { return nil }

func RestoreSavedDefault(SavedDefault) error { return nil }

func IfaceCarrier(string) bool { return false }

func LowestDefaultMetric() int { return 0 }

func LowestDefaultMetricExcept(string, net.IP, int) int { return 0 }

func GatewayOnLink(string, net.IP) bool { return false }

func ProcGateway(string) net.IP { return nil }

func BackupDefaultIsOSOwned(string) bool { return false }

func RetargetOwnedDefault(string, net.IP, net.IP, int) error { return nil }
