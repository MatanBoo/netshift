//go:build linux

package route

import (
	"context"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// WatchDefaultRoutes subscribes to IPv4/IPv6 route updates and signals notify.
// The subscription ends when ctx is cancelled. notify is never closed here.
func WatchDefaultRoutes(ctx context.Context, notify chan<- struct{}) error {
	updates := make(chan netlink.RouteUpdate, 8)
	done := make(chan struct{})
	defer close(done)

	errCh := make(chan error, 1)
	go func() {
		errCh <- netlink.RouteSubscribeWithOptions(updates, done, netlink.RouteSubscribeOptions{
			ListExisting: false,
		})
	}()

	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-errCh:
			if ctx.Err() != nil {
				return nil
			}
			return err
		case upd, ok := <-updates:
			if !ok {
				return nil
			}
			if !isDefault(upd.Route) {
				continue
			}
			if upd.Type != unix.RTM_NEWROUTE && upd.Type != unix.RTM_DELROUTE {
				continue
			}
			select {
			case notify <- struct{}{}:
			default:
			}
		}
	}
}

// Observe lists current IPv4 default-route metrics.
func (NetlinkManager) Observe() []Observed {
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return nil
	}
	out := make([]Observed, 0, 4)
	for _, r := range routes {
		if !isDefault(r) {
			continue
		}
		if len(r.MultiPath) > 0 {
			for _, hop := range r.MultiPath {
				if hop == nil {
					continue
				}
				link, err := netlink.LinkByIndex(hop.LinkIndex)
				if err != nil || link.Attrs() == nil {
					continue
				}
				out = append(out, Observed{Iface: link.Attrs().Name, Metric: r.Priority})
			}
			continue
		}
		link, err := netlink.LinkByIndex(r.LinkIndex)
		if err != nil || link.Attrs() == nil {
			continue
		}
		out = append(out, Observed{Iface: link.Attrs().Name, Metric: r.Priority})
	}
	return out
}
