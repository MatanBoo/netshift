package dhcp

import (
	"fmt"
	"strings"

	"github.com/MatanBoo/netshift/internal/tether"
)

// LinkView is the current kernel state of a candidate backup interface.
type LinkView struct {
	Name            string
	Exists          bool
	Up              bool
	Carrier         bool
	HasIPv4         bool
	HasDefaultRoute bool
	Address         string
	Gateway         string
}

// CanManage reports whether Auto-DHCP may touch iface.
func CanManage(iface, primary string) error {
	iface = strings.TrimSpace(iface)
	primary = strings.TrimSpace(primary)
	if iface == "" || strings.EqualFold(iface, "auto") {
		return fmt.Errorf("no backup interface to manage")
	}
	if tether.SkipName(iface, primary) {
		return fmt.Errorf("refusing to manage protected interface %s", iface)
	}
	if primary != "" && strings.EqualFold(iface, primary) {
		return fmt.Errorf("refusing to manage primary interface %s", iface)
	}
	return nil
}

// AlreadyConfigured reports whether another manager already gave the link a
// usable IPv4 address and default route. Auto-DHCP must leave that state alone.
func AlreadyConfigured(v LinkView) bool {
	return v.Exists && v.HasIPv4 && v.HasDefaultRoute
}

// NeedsBringUp reports whether Auto-DHCP should take action on the backup link.
func NeedsBringUp(v LinkView) bool {
	if !v.Exists {
		return false
	}
	return !v.Up || !v.HasIPv4 || !v.HasDefaultRoute
}

// SafeBackupMetric returns a default-route metric that cannot beat the primary.
func SafeBackupMetric(activeMetric, standbyMetric int) int {
	if activeMetric < 0 {
		activeMetric = 0
	}
	if standbyMetric > activeMetric {
		return standbyMetric
	}
	return activeMetric + 1
}
