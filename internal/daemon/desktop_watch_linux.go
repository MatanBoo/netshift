//go:build linux

package daemon

import (
	"context"
	"time"

	"github.com/vishvananda/netlink"
)

const desktopWatchDebounce = 200 * time.Millisecond

func (d *Daemon) startDesktopWatch(ctx context.Context) {
	if ctx == nil {
		return
	}
	go d.watchDesktopLinks(ctx)
}

func (d *Daemon) watchDesktopLinks(ctx context.Context) {
	backoff := 200 * time.Millisecond
	for ctx.Err() == nil {
		if d.runDesktopWatch(ctx) {
			return
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if backoff < 5*time.Second {
			backoff *= 2
		}
	}
}

// runDesktopWatch returns true when ctx is cancelled. A false return means
// every subscription closed and the caller should resubscribe.
func (d *Daemon) runDesktopWatch(ctx context.Context) bool {
	links := make(chan netlink.LinkUpdate, 8)
	addrs := make(chan netlink.AddrUpdate, 8)
	routes := make(chan netlink.RouteUpdate, 8)
	done := make(chan struct{})
	defer close(done)

	linkErr := netlink.LinkSubscribe(links, done)
	addrErr := netlink.AddrSubscribe(addrs, done)
	routeErr := netlink.RouteSubscribe(routes, done)
	if linkErr != nil {
		d.log.Debug("desktop link subscribe failed", "err", linkErr)
		links = nil
	}
	if addrErr != nil {
		d.log.Debug("desktop addr subscribe failed", "err", addrErr)
		addrs = nil
	}
	if routeErr != nil {
		d.log.Debug("desktop route subscribe failed", "err", routeErr)
		routes = nil
	}
	if links == nil && addrs == nil && routes == nil {
		return false
	}

	var debounce *time.Timer
	var debounceC <-chan time.Time
	flush := func() {
		d.markDesktopResolve()
		d.markRoutesDirty()
		d.refreshSavedDefaults()
		d.wakeRouteLoop()
	}
	arm := func() {
		if debounce == nil {
			debounce = time.NewTimer(desktopWatchDebounce)
			debounceC = debounce.C
			return
		}
		if !debounce.Stop() {
			select {
			case <-debounce.C:
			default:
			}
		}
		debounce.Reset(desktopWatchDebounce)
		debounceC = debounce.C
	}
	defer func() {
		if debounce != nil {
			debounce.Stop()
		}
	}()

	for {
		if links == nil && addrs == nil && routes == nil {
			return false
		}
		select {
		case <-ctx.Done():
			return true
		case <-debounceC:
			debounceC = nil
			flush()
		case _, ok := <-links:
			if !ok {
				links = nil
				continue
			}
			arm()
		case _, ok := <-addrs:
			if !ok {
				addrs = nil
				continue
			}
			arm()
		case _, ok := <-routes:
			if !ok {
				routes = nil
				continue
			}
			arm()
		}
	}
}
