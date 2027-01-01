//go:build linux

package route

import (
	"errors"
	"sync"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// One process-wide netlink handle avoids opening and closing an AF_NETLINK
// socket on every LinkByName / RouteList / AddrList call. Handle is not
// goroutine-safe, so callers serialize through nlMu.
var (
	nlMu sync.Mutex
	nlH  *netlink.Handle
)

func handleBroken(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, unix.EBADF) || errors.Is(err, unix.ENOTCONN) || errors.Is(err, unix.EINVAL)
}

func withNetlinkHandle(fn func(*netlink.Handle) error) error {
	nlMu.Lock()
	defer nlMu.Unlock()
	if nlH == nil {
		h, err := netlink.NewHandle()
		if err != nil {
			return err
		}
		nlH = h
	}
	err := fn(nlH)
	if handleBroken(err) {
		nlH.Close()
		nlH = nil
	}
	return err
}

func sharedHandleReady() bool {
	nlMu.Lock()
	defer nlMu.Unlock()
	return nlH != nil
}

func sharedOrFallback[T any](shared func() (T, error), fallback func() (T, error)) (T, error) {
	got, err := shared()
	if err != nil && !sharedHandleReady() {
		return fallback()
	}
	return got, err
}

// LinkByName looks up a link through the shared netlink handle.
func LinkByName(name string) (netlink.Link, error) {
	return sharedOrFallback(func() (netlink.Link, error) {
		var link netlink.Link
		err := withNetlinkHandle(func(h *netlink.Handle) error {
			var inner error
			link, inner = h.LinkByName(name)
			return inner
		})
		return link, err
	}, func() (netlink.Link, error) {
		return netlink.LinkByName(name)
	})
}

// LinkByIndex looks up a link through the shared netlink handle.
func LinkByIndex(index int) (netlink.Link, error) {
	return sharedOrFallback(func() (netlink.Link, error) {
		var link netlink.Link
		err := withNetlinkHandle(func(h *netlink.Handle) error {
			var inner error
			link, inner = h.LinkByIndex(index)
			return inner
		})
		return link, err
	}, func() (netlink.Link, error) {
		return netlink.LinkByIndex(index)
	})
}

// AddrList lists addresses through the shared netlink handle.
func AddrList(link netlink.Link, family int) ([]netlink.Addr, error) {
	return sharedOrFallback(func() ([]netlink.Addr, error) {
		var addrs []netlink.Addr
		err := withNetlinkHandle(func(h *netlink.Handle) error {
			var inner error
			addrs, inner = h.AddrList(link, family)
			return inner
		})
		return addrs, err
	}, func() ([]netlink.Addr, error) {
		return netlink.AddrList(link, family)
	})
}

// RouteList lists routes through the shared netlink handle.
func RouteList(link netlink.Link, family int) ([]netlink.Route, error) {
	return sharedOrFallback(func() ([]netlink.Route, error) {
		var routes []netlink.Route
		err := withNetlinkHandle(func(h *netlink.Handle) error {
			var inner error
			routes, inner = h.RouteList(link, family)
			return inner
		})
		return routes, err
	}, func() ([]netlink.Route, error) {
		return netlink.RouteList(link, family)
	})
}

// RouteListFiltered lists routes through the shared netlink handle.
func RouteListFiltered(family int, filter *netlink.Route, flags uint64) ([]netlink.Route, error) {
	return sharedOrFallback(func() ([]netlink.Route, error) {
		var routes []netlink.Route
		err := withNetlinkHandle(func(h *netlink.Handle) error {
			var inner error
			routes, inner = h.RouteListFiltered(family, filter, flags)
			return inner
		})
		return routes, err
	}, func() ([]netlink.Route, error) {
		return netlink.RouteListFiltered(family, filter, flags)
	})
}
