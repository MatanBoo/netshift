package detect

import "github.com/MatanBoo/netshift/internal/config"

// Result is the auto-detected primary/backup pair used by `netshift init`.
type Result struct {
	Primary config.DetectedLink
	Backup  config.DetectedLink
}

func fallback() Result {
	return Result{
		Primary: config.DetectedLink{Name: "eth0", Role: "primary"},
		Backup:  config.DetectedLink{Name: "usb0", Role: "backup"},
	}
}
