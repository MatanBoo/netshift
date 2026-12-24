//go:build !linux

package daemon

import (
	"log/slog"

	"github.com/MatanBoo/netshift/internal/dhcp"
	"github.com/MatanBoo/netshift/internal/tether"
)

func defaultDetector() tether.Detector {
	return tether.Detector{SysRoot: "/sys"}
}

func defaultMaintainer(log *slog.Logger) *dhcp.Maintainer {
	return &dhcp.Maintainer{Log: log}
}
