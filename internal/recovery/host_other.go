//go:build !linux

package recovery

import (
	"fmt"
	"time"
)

// Bounce is unavailable off Linux.
func (h *LiveHost) Bounce(iface string, pause time.Duration) error {
	return fmt.Errorf("link bounce is only supported on Linux")
}

// ResetUSB is unavailable off Linux.
func (h *LiveHost) ResetUSB(info LinkInfo) error {
	return fmt.Errorf("USB reset is only supported on Linux")
}

// AttachLiveAdmin is a no-op off Linux.
func AttachLiveAdmin(d Detector) Detector { return d }

func prepareLiveHost(h *LiveHost) {
	if h == nil {
		return
	}
	h.Detector.LookNM = NMDeviceState
}
