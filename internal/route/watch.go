package route

import (
	"context"
	"time"
)

const DefaultDebounce = 300 * time.Millisecond

// WatchFunc delivers coalesced route-change notifications until ctx ends.
type WatchFunc func(ctx context.Context, notify chan<- struct{}) error

// Debounce coalesces bursts on in into out. A pending timer is stopped on cancel.
func Debounce(ctx context.Context, in <-chan struct{}, wait time.Duration, out chan<- struct{}) {
	if wait <= 0 {
		wait = DefaultDebounce
	}
	var timer *time.Timer
	var timerC <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-in:
			if !ok {
				return
			}
			if timer == nil {
				timer = time.NewTimer(wait)
			} else {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(wait)
			}
			timerC = timer.C
		case <-timerC:
			timerC = nil
			select {
			case out <- struct{}{}:
			default:
			}
		}
	}
}
