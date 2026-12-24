//go:build linux

package daemon

import (
	"log/slog"

	"github.com/MatanBoo/netshift/internal/dhcp"
	"github.com/MatanBoo/netshift/internal/tether"
)

func defaultDetector() tether.Detector {
	return tether.System()
}

func defaultMaintainer(log *slog.Logger) *dhcp.Maintainer {
	m := dhcp.NewLinuxMaintainer()
	m.Log = log
	return m
}
