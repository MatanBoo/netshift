//go:build !linux

package route

import "context"

// WatchDefaultRoutes is a no-op on non-Linux hosts.
func WatchDefaultRoutes(ctx context.Context, notify chan<- struct{}) error {
	<-ctx.Done()
	return nil
}
