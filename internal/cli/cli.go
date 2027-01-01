package cli

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/detect"
	"github.com/MatanBoo/netshift/internal/history"
	"github.com/MatanBoo/netshift/internal/version"
)

func Run(args []string) int {
	if len(args) < 1 {
		printUsage()
		return 2
	}
	switch args[0] {
	case "daemon":
		return cmdDaemon(args[1:])
	case "service":
		return cmdService(args[1:])
	case "status":
		return cmdStatus(args[1:])
	case "switch":
		return cmdSwitch(args[1:])
	case "auto":
		return cmdAuto(args[1:])
	case "auto-dhcp":
		return cmdAutoDHCP(args[1:])
	case "cellular-saver":
		return cmdCellularSaver(args[1:])
	case "usage":
		return cmdUsage(args[1:])
	case "data-cap":
		return cmdDataCap(args[1:])
	case "test-failover":
		return cmdTestFailover(args[1:])
	case "thresholds":
		return cmdThresholds(args[1:])
	case "profile":
		return cmdProfile(args[1:])
	case "nm", "network-manager", "netmgr":
		return cmdNetworkManager(args[1:])
	case "balance":
		return cmdBalance(args[1:])
	case "vpn":
		return cmdVPN(args[1:])
	case "metrics":
		return cmdMetrics(args[1:])
	case "notify":
		return cmdNotify(args[1:])
	case "web-auth":
		return cmdWebAuth(args[1:])
	case "web":
		return cmdWeb(args[1:])
	case "web-lang":
		return cmdWebLang(args[1:])
	case "interfaces":
		return cmdInterfaces(args[1:])
	case "hooks":
		return cmdHooks(args[1:])
	case "dns":
		return cmdDNS(args[1:])
	case "conntrack":
		return cmdConntrack(args[1:])
	case "ipv6":
		return cmdIPv6(args[1:])
	case "rpfilter", "rp-filter", "rp_filter":
		return cmdRPFilter(args[1:])
	case "recovery":
		return cmdRecovery(args[1:])
	case "doctor":
		return cmdDoctor(args[1:])
	case "speedtest":
		return cmdSpeedtest(args[1:])
	case "integrations":
		return cmdIntegrations(args[1:])
	case "history":
		return cmdHistory(args[1:])
	case "init":
		return cmdInit(args[1:])
	case "validate":
		return cmdValidate(args[1:])
	case "config":
		return cmdConfig(args[1:])
	case "support-bundle":
		return cmdSupportBundle(args[1:])
	case "completion":
		return cmdCompletion(args[1:])
	case "version":
		fmt.Println(version.String())
		return 0
	case "help", "-h", "--help":
		printUsage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
		printUsage()
		return 2
	}
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `netshift — Linux multi-WAN failover daemon and CLI

Usage:
  netshift daemon [--config path]
  netshift service [status|start|stop|restart|desktop-defaults]
  netshift status [--json] [--socket path] [--config path]
  netshift switch <primary|backup|interface> [--json] [--socket path] [--config path]
  netshift auto [--json] [--socket path] [--config path]
  netshift auto-dhcp [on|off] [--json] [--socket path] [--config path]
  netshift cellular-saver [on|off] [--interval 30s] [--interfaces usb0,usb1] [--json] [--socket path] [--config path]
  netshift usage [reset] [--json] [--socket path] [--config path]
  netshift data-cap [on|off] [--limit 5GB|500MB] [--action alert|pause] [--interfaces usb0] [--override] [--json] [--socket path] [--config path]
  netshift test-failover [--duration 15s] [--json] [--socket path] [--config path]
  netshift thresholds [--latency 150ms] [--loss 20] [--interval 2s] [--cooldown 30s] [--recovery 60s] [--json] [--socket path] [--config path]
  netshift profile [set <balanced|gaming|server>] [--json] [--socket path] [--config path]
  netshift nm [status|mode <auto|enabled|disabled>] [--json] [--socket path] [--config path]
  netshift netmgr [status|mode <auto|enabled|disabled>] [--json] [--socket path] [--config path]
  netshift balance [status|set <off|auto|on>|off|auto|on] [--allow-metered on|off] [--weight iface=N] [--overflow-mbps N] [--overflow-latency-ms N] [--cooldown N] [--json] [--socket path] [--config path]
  netshift vpn [status|mode <auto|protect|off>] [--json] [--socket path] [--config path]
  netshift metrics [--range 24h|7d] [--json] [--socket path] [--config path]
  netshift notify [list|on|off|test [channel]] [--json] [--socket path] [--config path]
  netshift notify <channel> [on|off|test] [--json]
  netshift notify <channel> set [channel flags] [--json]
  netshift notify events [--failover on|off] [--failback on|off] [--manual on|off] [--link-down on|off] [--link-up on|off] [--json]
  netshift web-auth [status|set|disable] [--password-stdin] [--socket path] [--config path]
  netshift web lang [list|auto|en|he|ar|ru|es|pt|fr|de|zh] [--json] [--socket path] [--config path]
  netshift web-lang [list|auto|en|he|ar|ru|es|pt|fr|de|zh] [--json] [--socket path] [--config path]
  netshift web trust-usb [on|off|status] [--json] [--socket path] [--config path]
  netshift interfaces [--json] [--socket path] [--config path]
  netshift interfaces reorder <iface1,iface2,...> [--json] [--socket path] [--config path]
  netshift hooks [on|off] [--on-failover cmd] [--on-failback cmd] [--on-degraded cmd] [--test event] [--json]
  netshift dns [status|mode <auto|off>|flush] [--json] [--socket path] [--config path]
  netshift conntrack [status|mode <auto|off>|flush] [--json] [--socket path] [--config path]
  netshift ipv6 [status|mode <auto|off>] [--json] [--socket path] [--config path]
  netshift rpfilter [status|mode <auto|off>] [--json] [--socket path] [--config path]
  netshift recovery [status|enable|disable|set|trigger <iface>] [--after 30s] [--cooldown 120s] [--scope usb|all] [--max-attempts N] [--hook cmd] [--json]
  netshift doctor [--json] [--socket path] [--config path]
  netshift speedtest [iface] [--json] [--socket path] [--config path]
  netshift integrations [--json] [--socket path] [--config path]
  netshift history [--limit N] [--json] [--socket path] [--config path]
  netshift init [--output path]
  netshift validate [--config path]
  netshift config show [--json] [--socket path] [--config path]
  netshift config validate [path]
  netshift config apply <path> [--confirm] [--timeout 60s]
  netshift config confirm
  netshift config rollback
  netshift config status
  netshift support-bundle [-o path.tar.gz]
  netshift completion <bash|zsh|fish>
  netshift version
`)
}

func cmdInit(args []string) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	output := fs.String("output", "", "write starter config to this path (default: stdout)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	detected := detect.Interfaces()
	if err := config.WriteStarter(*output, detected.Primary, detected.Backup); err != nil {
		fmt.Fprintf(os.Stderr, "init failed: %v\n", err)
		return 1
	}
	if *output != "" && *output != "-" {
		fmt.Fprintf(os.Stderr, "wrote starter config to %s\n", *output)
	}
	return 0
}

func cmdValidate(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	cfgPath := fs.String("config", config.DefaultPath, "config file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if _, err := config.Load(*cfgPath); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	fmt.Printf("%s is valid\n", *cfgPath)
	return 0
}

func cmdStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var st api.Status
	if err := apiGET(sock, "/v1/status", &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st)
	}
	printStatus(st)
	return 0
}

func cmdSwitch(args []string) int {
	fs := flag.NewFlagSet("switch", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	target, flagArgs := splitTargetAndFlags(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	if target == "" || fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: netshift switch <primary|backup|interface>")
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var st api.Status
	if err := apiPOST(sock, "/v1/switch", api.SwitchRequest{Target: target}, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st)
	}
	fmt.Printf("manual override: active interface is %s\n", st.Active)
	return 0
}

// splitTargetAndFlags lets `switch` accept flags before or after the target.
func splitTargetAndFlags(args []string) (string, []string) {
	var target string
	var flags []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			if i+1 < len(args) && target == "" {
				target = args[i+1]
			}
			break
		}
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				// Boolean flags used by this CLI never take a value; --socket/--config do.
				if a == "-socket" || a == "--socket" || a == "-config" || a == "--config" ||
					a == "-timeout" || a == "--timeout" || a == "-o" || a == "--output" {
					i++
					flags = append(flags, args[i])
				}
			}
			continue
		}
		if target == "" {
			target = a
			continue
		}
		flags = append(flags, a)
	}
	return target, flags
}

func cmdAuto(args []string) int {
	fs := flag.NewFlagSet("auto", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var st api.Status
	if err := apiPOST(sock, "/v1/auto", map[string]any{}, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st)
	}
	fmt.Printf("automatic mode: active interface is %s\n", st.Active)
	return 0
}

func cmdAutoDHCP(args []string) int {
	fs := flag.NewFlagSet("auto-dhcp", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	mode, flagArgs := splitTargetAndFlags(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	if mode == "" {
		var st api.Status
		if err := apiGET(sock, "/v1/status", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		state := "off"
		if st.AutoDHCP {
			state = "on"
		}
		fmt.Printf("auto-dhcp is %s", state)
		if st.BackupInterface != "" {
			fmt.Printf(" (backup %s)", st.BackupInterface)
		}
		fmt.Println()
		return 0
	}
	var enabled bool
	switch strings.ToLower(mode) {
	case "on", "true", "enable", "enabled":
		enabled = true
	case "off", "false", "disable", "disabled":
		enabled = false
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift auto-dhcp [on|off]")
		return 2
	}
	var st api.Status
	if err := apiPOST(sock, "/v1/auto-dhcp", api.AutoDHCPRequest{Enabled: &enabled}, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st)
	}
	state := "off"
	if st.AutoDHCP {
		state = "on"
	}
	fmt.Printf("auto-dhcp is %s\n", state)
	return 0
}

func cmdHistory(args []string) int {
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	limit := fs.Int("limit", 20, "maximum events to show")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var resp struct {
		Events []history.Event `json:"events"`
	}
	if err := apiGET(sock, fmt.Sprintf("/v1/history?limit=%d", *limit), &resp); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(resp)
	}
	if len(resp.Events) == 0 {
		fmt.Println("no failover events recorded")
		return 0
	}
	for _, ev := range resp.Events {
		fmt.Printf("%s  %s -> %s  [%s]  %s\n", ev.Time.Format(time.RFC3339), ev.From, ev.To, ev.Mode, ev.Reason)
	}
	return 0
}

func clientFlags(fs *flag.FlagSet) (socket, cfgPath *string) {
	socket = fs.String("socket", "", "daemon Unix socket")
	cfgPath = fs.String("config", config.DefaultPath, "config file used to discover the socket")
	return socket, cfgPath
}

func resolveSocket(socket, cfgPath string) string {
	if socket != "" {
		return socket
	}
	if cfg, err := config.Load(cfgPath); err == nil && cfg.API.Socket != "" {
		return cfg.API.Socket
	}
	return config.DefaultSocket
}

func apiGET(socket, path string, out any) error {
	client := api.UnixClient(socket)
	resp, err := client.Get("http://netshift" + path)
	if err != nil {
		return fmt.Errorf("cannot connect to netshift daemon at %s: %w", socket, err)
	}
	defer resp.Body.Close()
	return decodeAPI(resp, out)
}

func apiPOST(socket, path string, body any, out any) error {
	client := api.UnixClient(socket)
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	resp, err := client.Post("http://netshift"+path, "application/json", bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("cannot connect to netshift daemon at %s: %w", socket, err)
	}
	defer resp.Body.Close()
	return decodeAPI(resp, out)
}

func decodeAPI(resp *http.Response, out any) error {
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var er api.ErrorResponse
		if json.Unmarshal(data, &er) == nil && er.Error != "" {
			return fmt.Errorf("%s", er.Error)
		}
		return fmt.Errorf("daemon returned HTTP %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

func printJSON(v any) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	return 0
}

func printStatus(st api.Status) {
	fmt.Printf("Mode:        %s\n", st.Mode)
	fmt.Printf("Active:      %s (%s)\n", st.Active, st.ActiveRole)
	fmt.Printf("Uptime:      %s\n", st.Uptime)
	autoDHCP := "off"
	if st.AutoDHCP {
		autoDHCP = "on"
	}
	fmt.Printf("Auto-DHCP:   %s\n", autoDHCP)
	eco := "off"
	if st.EcoStandby {
		eco = "on"
	}
	fmt.Printf("Cellular Saver: %s", eco)
	if st.BackupProbeInterval != "" {
		fmt.Printf(" (standby probes every %s)", st.BackupProbeInterval)
	}
	fmt.Println()
	if len(st.CellularSaver.Interfaces) > 0 {
		fmt.Printf("Saver links: %s\n", strings.Join(st.CellularSaver.Interfaces, ", "))
	}
	if st.DataCap.Enabled {
		fmt.Printf("Data Cap:    on  %s / %s", formatBytes(st.DataCap.UsedBytes), formatBytes(st.DataCap.LimitBytes))
		if st.DataCap.LimitBytes > 0 {
			fmt.Printf(" (%.1f%%)", st.DataCap.UsedPercent)
		}
		if st.DataCap.Action != "" {
			fmt.Printf("  %s", st.DataCap.Action)
		}
		if st.DataCap.Reached {
			fmt.Printf("  reached")
		}
		if st.DataCap.Override {
			fmt.Printf("  override")
		}
		fmt.Println()
	}
	if !st.Usage.ResetAt.IsZero() {
		fmt.Printf("Usage reset: %s\n", st.Usage.ResetAt.Local().Format(time.RFC3339))
	}
	if st.FailoverTest.Running {
		fmt.Printf("Failover test: running (%.0fs left)\n", st.FailoverTest.RemainingSeconds)
	}
	if st.BackupInterface != "" {
		fmt.Printf("Backup:      %s\n", st.BackupInterface)
	}
	if st.MonitorOnly || st.UsableConnections == 1 {
		fmt.Println(oneConnectionMessage())
	}
	if st.RouteNote != "" {
		fmt.Printf("Route:       %s\n", st.RouteNote)
	}
	if st.Profile.Current != "" {
		fmt.Printf("Profile:     %s\n", st.Profile.Current)
	}
	if st.LoadBalance.Mode != "" && st.LoadBalance.Mode != "off" {
		fmt.Printf("Load Balance: %s", st.LoadBalance.Mode)
		if st.LoadBalance.Splitting {
			fmt.Printf("  splitting")
		}
		if st.LoadBalance.OverflowReason == "vpn_protect" {
			fmt.Printf("  vpn_protect")
		}
		fmt.Println()
	}
	if st.Recovery.After != "" || st.Recovery.Enabled || len(st.Recovery.Links) > 0 {
		fmt.Printf("Recovery:    %s  after=%s cooldown=%s scope=%s max=%d", onOff(st.Recovery.Enabled), emptyDash(st.Recovery.After), emptyDash(st.Recovery.Cooldown), emptyDash(st.Recovery.Scope), st.Recovery.MaxAttempts)
		for _, link := range st.Recovery.Links {
			if link.State == "" || link.State == "idle" {
				continue
			}
			fmt.Printf("  %s=%s", link.Name, link.State)
			if link.Reason != "" {
				fmt.Printf("(%s)", link.Reason)
			}
		}
		fmt.Println()
	}
	if rpFilterNeedsStatus(st.RPFilter) {
		rp := st.RPFilter
		fmt.Printf("rp_filter:   mode=%s all=%d healthy=%s", emptyDash(rp.Mode), rp.All, onOff(rp.Healthy))
		for _, iface := range rp.Interfaces {
			if !iface.Adjusted && iface.Effective != 1 {
				continue
			}
			fmt.Printf("  %s=%d/eff=%d", iface.Name, iface.Value, iface.Effective)
			if iface.Adjusted {
				fmt.Printf(" adjusted")
			}
		}
		if rp.LastError != "" {
			fmt.Printf("  warning=%s", rp.LastError)
		}
		fmt.Println()
	}
	if st.IPv6.Mode != "" {
		fmt.Printf("IPv6:        mode=%s available=%s", st.IPv6.Mode, onOff(st.IPv6.Available))
		for _, iface := range st.IPv6.Interfaces {
			if iface.Address == "" && iface.Gateway == "" && !iface.DefaultActive && !iface.Suppressed {
				continue
			}
			fmt.Printf("  %s", iface.Name)
			if iface.Address != "" {
				fmt.Printf("=%s", iface.Address)
			}
			if iface.Gateway != "" {
				fmt.Printf(" gw=%s", iface.Gateway)
			}
			if iface.Suppressed {
				fmt.Printf(" suppressed")
			} else if iface.DefaultActive {
				fmt.Printf(" active")
			}
		}
		fmt.Println()
	}
	if len(st.Conntrack.DetectedBridges) > 0 || st.Conntrack.Mode != "" {
		fmt.Printf("Containers/Conntrack: mode=%s available=%s", emptyDash(st.Conntrack.Mode), onOff(st.Conntrack.Available))
		if len(st.Conntrack.DetectedBridges) > 0 {
			fmt.Printf(" bridges=%s", strings.Join(st.Conntrack.DetectedBridges, ","))
		}
		if st.Conntrack.LastFlushIP != "" {
			fmt.Printf(" last_flush=%s count=%d", st.Conntrack.LastFlushIP, st.Conntrack.LastFlushedCount)
		}
		fmt.Println()
	}
	if st.DNS.Mode != "" {
		fmt.Printf("DNS:         mode=%s backend=%s", st.DNS.Mode, emptyDash(st.DNS.Backend))
		if st.DNS.ActiveInterface != "" {
			fmt.Printf(" iface=%s", st.DNS.ActiveInterface)
		}
		if st.DNS.FallbackActive {
			fmt.Printf(" fallback")
		}
		if st.DNS.Healthy {
			fmt.Printf(" healthy")
		} else if st.DNS.Mode != "off" {
			fmt.Printf(" unhealthy")
		}
		fmt.Println()
	}
	if st.VPN.Mode != "" {
		fmt.Printf("VPN:         mode=%s", st.VPN.Mode)
		if len(st.VPN.Interfaces) == 0 {
			fmt.Printf("  none detected")
		} else {
			for _, iface := range st.VPN.Interfaces {
				fmt.Printf("  %s(%s/%s)", iface.Name, iface.Kind, iface.Path)
			}
			if st.VPN.PauseECMP {
				fmt.Printf("  protected")
			}
		}
		fmt.Println()
	}
	if networkManagerVisible(st.NetworkManager) {
		managers := strings.Join(st.NetworkManager.DetectedManagers, ",")
		if managers == "" {
			managers = onOff(st.NetworkManager.Detected)
		}
		fmt.Printf("Network managers: detected=%s mode=%s active=%s reconciliations=%d",
			managers, st.NetworkManager.Mode, onOff(st.NetworkManager.Active), st.NetworkManager.Reconciliations)
		if st.NetworkManager.LastReconcileAt != nil {
			fmt.Printf(" last=%s", st.NetworkManager.LastReconcileAt.Local().Format(time.RFC3339))
		}
		fmt.Println()
	}
	if st.WebListen != "" {
		fmt.Printf("Web UI:      http://%s\n", st.WebListen)
	}
	if st.LastSwitch != nil {
		fmt.Printf("Last switch: %s  %s -> %s  (%s)\n", st.LastSwitch.Time.Format(time.RFC3339), st.LastSwitch.From, st.LastSwitch.To, st.LastSwitch.Reason)
	} else {
		fmt.Printf("Last switch: none\n")
	}
	fmt.Println()
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "INTERFACE\tROLE\tSTATE\tLOSS\tAVG\tP95\tLINK\tIP\tGATEWAY\tRX\tTX\tTOTAL")
	for _, iface := range st.Interfaces {
		link := "down"
		if iface.LinkUp {
			link = "up"
		}
		ip := iface.Address
		if ip == "" {
			ip = "-"
		}
		gw := iface.Gateway
		if gw == "" {
			gw = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%.1f%%\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			iface.Name, iface.Role, iface.State, iface.LossPct, iface.AvgLatency, iface.P95Latency, link, ip, gw,
			formatBytes(iface.RXBytes), formatBytes(iface.TXBytes), formatBytes(iface.TotalBytes))
	}
	_ = w.Flush()
}

func networkManagerVisible(st api.NetworkManagerStatus) bool {
	if len(st.DetectedManagers) > 0 || st.Detected || st.Active {
		return true
	}
	return st.Mode == "enabled" || (st.Mode != "" && st.Mode != "auto")
}
