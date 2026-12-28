//go:build !linux

package route

func (NetlinkManager) DropDefaults(ifaces ...string) error { return nil }
