//go:build linux

package cli

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/daemon"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
)

func cmdDaemon(args []string) int {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	cfgPath := fs.String("config", config.DefaultPath, "config file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if overlaid, overlayErr := config.OverlayStateFile(cfg); overlayErr != nil {
		fmt.Fprintf(os.Stderr, "warning: %v\n", overlayErr)
	} else {
		cfg = overlaid
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: daemon.ParseLogLevel(cfg.Log.Level)}))
	d := daemon.New(
		cfg,
		log,
		probe.LinuxChecker{},
		probe.NewLinuxProber(cfg.HasMethod("tcp"), cfg.HasMethod("icmp"), cfg.Probes.TCPPorts),
		route.NetlinkManager{},
	)
	d.SetConfigPath(*cfgPath)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("starting netshift daemon", "config", *cfgPath, "state", cfg.StateFile, "primary", cfg.Interfaces.Primary.Name, "backup", cfg.Interfaces.Backup.Name, "auto_dhcp", cfg.AutoDHCP, "eco_standby", cfg.EcoStandby, "web", cfg.Web.Enabled, "web_listen", cfg.Web.Listen)
	if err := d.Run(ctx); err != nil {
		log.Error("daemon exited", "err", err)
		return 1
	}
	return 0
}
