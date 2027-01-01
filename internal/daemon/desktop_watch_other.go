//go:build !linux

package daemon

import "context"

func (d *Daemon) startDesktopWatch(context.Context) {}
