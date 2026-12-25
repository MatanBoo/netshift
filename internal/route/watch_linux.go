//go:build linux

package route

import (
	"context"

	"github.com/MatanBoo/netshift/internal/vpn"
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
			if !isDefault(upd.Route) && !isDefault6(upd.Route) {
				continue
			}
			if IsIPv6LinkLocalRoute(upd.Dst) {
				continue
			}
			if upd.Table != 0 && upd.Table != unix.RT_TABLE_MAIN {
				continue
			}
			if vpn.IsSplitDefault(upd.Dst) || vpn.IsSplitDefault6(upd.Dst) {
				continue
			}
			if upd.LinkIndex > 0 {
				if link, err := netlink.LinkByIndex(upd.LinkIndex); err == nil && link.Attrs() != nil {
					if vpn.IsVPNInterface(link.Attrs().Name, link.Type(), "") {
						continue
					}
				}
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

func isDefault6(r netlink.Route) bool {
	if r.Dst == nil {
		return r.Family == netlink.FAMILY_V6 || (r.Gw != nil && r.Gw.To4() == nil && r.Gw.To16() != nil)
	}
	return IsIPv6Default(r.Dst)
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
		if r.Table != 0 && r.Table != 254 {
			continue
		}
		if vpn.IsSplitDefault(r.Dst) {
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
				if vpn.IsVPNInterface(link.Attrs().Name, link.Type(), "") {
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
		if vpn.IsVPNInterface(link.Attrs().Name, link.Type(), "") {
			continue
		}
		out = append(out, Observed{Iface: link.Attrs().Name, Metric: r.Priority})
	}
	return out
}
