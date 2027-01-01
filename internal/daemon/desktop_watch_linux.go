//go:build linux

package daemon

import (
	"context"

	"github.com/vishvananda/netlink"
)

func (d *Daemon) startDesktopWatch(ctx context.Context) {
	if ctx == nil {
		return
	}
	go d.watchDesktopLinks(ctx)
}

func (d *Daemon) watchDesktopLinks(ctx context.Context) {
	links := make(chan netlink.LinkUpdate, 8)
	addrs := make(chan netlink.AddrUpdate, 8)
	routes := make(chan netlink.RouteUpdate, 8)
	done := make(chan struct{})
	defer close(done)
	_ = netlink.LinkSubscribe(links, done)
	_ = netlink.AddrSubscribe(addrs, done)
	_ = netlink.RouteSubscribe(routes, done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-links:
			d.markDesktopResolve()
			d.refreshSavedDefaults()
		case <-addrs:
			d.markDesktopResolve()
			d.refreshSavedDefaults()
		case <-routes:
			d.markDesktopResolve()
			d.refreshSavedDefaults()
		}
	}
}
