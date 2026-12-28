package cli

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/doctor"
	"github.com/MatanBoo/netshift/internal/notify"
	"github.com/MatanBoo/netshift/internal/rpfilter"
	"github.com/MatanBoo/netshift/internal/usage"
)

var cliValueFlags = map[string]bool{
	"-socket": true, "--socket": true,
	"-config": true, "--config": true,
	"-interval": true, "--interval": true,
	"-interfaces": true, "--interfaces": true,
	"-limit": true, "--limit": true,
	"-action": true, "--action": true,
	"-duration": true, "--duration": true,
	"-latency": true, "--latency": true,
	"-loss": true, "--loss": true,
	"-cooldown": true, "--cooldown": true,
	"-recovery": true, "--recovery": true,
	"-range": true, "--range": true,
	"-on-failover": true, "--on-failover": true,
	"-on-failback": true, "--on-failback": true,
	"-on-degraded": true, "--on-degraded": true,
	"-test": true, "--test": true,
	"-set": true, "--set": true,
	"-timeout": true, "--timeout": true,
	"-webhook-url": true, "--webhook-url": true,
	"-bot-token": true, "--bot-token": true,
	"-chat-id": true, "--chat-id": true,
	"-server-url": true, "--server-url": true,
	"-topic": true, "--topic": true,
	"-token": true, "--token": true,
	"-priority": true, "--priority": true,
	"-url": true, "--url": true,
	"-header": true, "--header": true,
	"-host": true, "--host": true,
	"-port": true, "--port": true,
	"-username": true, "--username": true,
	"-password": true, "--password": true,
	"-from": true, "--from": true,
	"-to": true, "--to": true,
	"-api-token": true, "--api-token": true,
	"-user-key": true, "--user-key": true,
	"-app-token": true, "--app-token": true,
	"-clear": true, "--clear": true,
	"-allow-metered": true, "--allow-metered": true,
	"-failover": true, "--failover": true,
	"-failback": true, "--failback": true,
	"-manual": true, "--manual": true,
	"-link-down": true, "--link-down": true,
	"-link-up": true, "--link-up": true,
	"-weight": true, "--weight": true,
	"-weights": true, "--weights": true,
	"-overflow-mbps": true, "--overflow-mbps": true,
	"-overflow-latency-ms": true, "--overflow-latency-ms": true,
	"-after": true, "--after": true,
	"-scope": true, "--scope": true,
	"-max-attempts": true, "--max-attempts": true,
	"-hook": true, "--hook": true,
	"-o": true, "--output": true,
}

func cmdCellularSaver(args []string) int {
	fs := flag.NewFlagSet("cellular-saver", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	interval := fs.String("interval", "", "standby probe interval, such as 30s")
	interfaces := fs.String("interfaces", "", "comma-separated interfaces")
	socket, cfgPath := clientFlags(fs)
	mode, flagArgs := splitModeAndFlags(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	req := api.EcoStandbyRequest{}
	if mode != "" {
		enabled, ok := parseOnOff(mode)
		if !ok {
			fmt.Fprintln(os.Stderr, "usage: netshift cellular-saver [on|off] [--interval 30s] [--interfaces usb0,usb1]")
			return 2
		}
		req.Enabled = &enabled
	}
	if strings.TrimSpace(*interval) != "" {
		secs, err := parseIntervalSeconds(*interval)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
		req.IntervalSeconds = &secs
	}
	if flagWasSet(fs, "interfaces") {
		names := splitCSV(*interfaces)
		req.Interfaces = &names
	}
	var st api.Status
	if req.HasUpdate() {
		if err := apiPOST(sock, "/v1/eco-standby", req, &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
	} else if err := apiGET(sock, "/v1/status", &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st.CellularSaver)
	}
	printCellularSaver(st)
	return 0
}

func cmdUsage(args []string) int {
	fs := flag.NewFlagSet("usage", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	mode, flagArgs := splitModeAndFlags(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var st api.Status
	switch strings.ToLower(mode) {
	case "":
		if err := apiGET(sock, "/v1/status", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
	case "reset":
		if err := apiPOST(sock, "/v1/usage/reset", map[string]any{}, &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift usage [reset]")
		return 2
	}
	if *asJSON {
		return printJSON(usageView(st))
	}
	if mode == "reset" {
		fmt.Println("usage counters reset")
	}
	printUsageStatus(st)
	return 0
}

func cmdDataCap(args []string) int {
	fs := flag.NewFlagSet("data-cap", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	limit := fs.String("limit", "", "cap such as 5GB or 500MB")
	action := fs.String("action", "", "alert or pause")
	interfaces := fs.String("interfaces", "", "comma-separated interfaces")
	override := fs.Bool("override", false, "allow automatic failover after the cap is reached")
	socket, cfgPath := clientFlags(fs)
	mode, flagArgs := splitModeAndFlags(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	req := api.DataCapRequest{}
	if mode != "" {
		if strings.EqualFold(mode, "override") {
			on := true
			req.Override = &on
		} else {
			enabled, ok := parseOnOff(mode)
			if !ok {
				fmt.Fprintln(os.Stderr, "usage: netshift data-cap [on|off] [--limit 5GB|500MB] [--action alert|pause] [--interfaces usb0]")
				return 2
			}
			req.Enabled = &enabled
		}
	}
	if strings.TrimSpace(*limit) != "" {
		value, unit, err := parseLimitFlag(*limit)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
		req.LimitValue = &value
		req.LimitUnit = &unit
	}
	if strings.TrimSpace(*action) != "" {
		mapped, err := parseCapAction(*action)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
		req.Action = &mapped
	}
	if flagWasSet(fs, "interfaces") {
		names := splitCSV(*interfaces)
		req.Interfaces = &names
	}
	if *override {
		on := true
		req.Override = &on
	}
	var st api.Status
	if req.HasUpdate() {
		if err := apiPOST(sock, "/v1/data-cap", req, &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
	} else if err := apiGET(sock, "/v1/status", &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st.DataCap)
	}
	printDataCap(st)
	return 0
}

func cmdTestFailover(args []string) int {
	fs := flag.NewFlagSet("test-failover", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	duration := fs.String("duration", "15s", "test duration, 1s to 60s")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dur, err := parseFlexibleDuration(*duration)
	if err != nil || dur < time.Second || dur > 60*time.Second {
		fmt.Fprintln(os.Stderr, "duration must be between 1s and 60s")
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var st api.Status
	req := api.FailoverTestRequest{DurationSeconds: int(dur.Round(time.Second) / time.Second)}
	if err := apiPOST(sock, "/v1/failover/test", req, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if !*asJSON {
		fmt.Printf("failover test started: active %s for %s\n", st.Active, dur)
	}
	deadline := time.Now().Add(dur + 5*time.Second)
	for st.FailoverTest.Running && time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		if err := apiGET(sock, "/v1/status", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
	}
	if st.FailoverTest.Running {
		fmt.Fprintln(os.Stderr, "failover test is still running; the daemon will restore primary on its own timer")
		if *asJSON {
			return printJSON(st)
		}
		return 1
	}
	if *asJSON {
		return printJSON(map[string]any{
			"result": "complete",
			"status": st,
		})
	}
	fmt.Printf("failover test complete: active %s (%s), mode %s\n", st.Active, st.ActiveRole, st.Mode)
	return 0
}

func cmdThresholds(args []string) int {
	fs := flag.NewFlagSet("thresholds", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	latency := fs.String("latency", "", "latency threshold, such as 150ms")
	loss := fs.String("loss", "", "packet loss threshold percent")
	interval := fs.String("interval", "", "probe interval, such as 2s")
	cooldown := fs.String("cooldown", "", "failover cooldown, such as 30s")
	recovery := fs.String("recovery", "", "recovery window, such as 60s")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	req := api.ThresholdsRequest{}
	if strings.TrimSpace(*latency) != "" {
		ms, err := parseLatencyMs(*latency)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
		req.LatencyThresholdMs = &ms
	}
	if strings.TrimSpace(*loss) != "" {
		pct, err := strconv.ParseFloat(strings.TrimSpace(*loss), 64)
		if err != nil {
			fmt.Fprintln(os.Stderr, "loss must be a percentage such as 20")
			return 2
		}
		req.PacketLossThreshold = &pct
	}
	if strings.TrimSpace(*interval) != "" {
		dur, err := parseFlexibleDuration(*interval)
		if err != nil {
			fmt.Fprintf(os.Stderr, "interval: %v\n", err)
			return 2
		}
		s := dur.String()
		req.ProbeInterval = &s
	}
	if strings.TrimSpace(*cooldown) != "" {
		dur, err := parseFlexibleDuration(*cooldown)
		if err != nil {
			fmt.Fprintf(os.Stderr, "cooldown: %v\n", err)
			return 2
		}
		s := dur.String()
		req.Cooldown = &s
	}
	if strings.TrimSpace(*recovery) != "" {
		dur, err := parseFlexibleDuration(*recovery)
		if err != nil {
			fmt.Fprintf(os.Stderr, "recovery: %v\n", err)
			return 2
		}
		s := dur.String()
		req.RecoveryWindow = &s
	}
	var st api.Status
	if req.HasUpdate() {
		if err := apiPOST(sock, "/v1/thresholds", req, &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
	} else if err := apiGET(sock, "/v1/status", &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st.Thresholds)
	}
	printThresholds(st.Thresholds)
	return 0
}

func cmdMetrics(args []string) int {
	fs := flag.NewFlagSet("metrics", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	rangeName := fs.String("range", "24h", "24h or 7d")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var got api.MetricsResponse
	if err := apiGET(sock, "/v1/metrics?range="+*rangeName, &got); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(got)
	}
	fmt.Printf("Metrics range %s (%s buckets)\n", got.Range, got.Interval)
	for _, series := range got.Interfaces {
		fmt.Printf("\n%s", series.Name)
		if series.Role != "" {
			fmt.Printf(" (%s)", series.Role)
		}
		fmt.Println()
		if len(series.Points) == 0 {
			fmt.Println("  no samples yet")
			continue
		}
		last := series.Points[len(series.Points)-1]
		fmt.Printf("  points: %d  latest avg %.1fms  loss %.1f%%\n", len(series.Points), last.AvgLatencyMs, last.LossPct)
	}
	return 0
}

var notifyChannels = []string{"discord", "telegram", "ntfy", "webhook", "slack", "email", "pushover", "gotify", "teams"}

func isNotifyChannel(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, ch := range notifyChannels {
		if ch == name {
			return true
		}
	}
	return false
}

func cmdNotify(args []string) int {
	fs := flag.NewFlagSet("notify", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	webhookURL := fs.String("webhook-url", "", "channel webhook URL")
	botToken := fs.String("bot-token", "", "Telegram bot token")
	chatID := fs.String("chat-id", "", "Telegram chat ID")
	serverURL := fs.String("server-url", "", "ntfy or Gotify server URL")
	topic := fs.String("topic", "", "ntfy topic")
	token := fs.String("token", "", "ntfy access token")
	priority := fs.String("priority", "", "ntfy or Pushover priority")
	hookURL := fs.String("url", "", "generic webhook URL")
	header := fs.String("header", "", "generic webhook header, Key: Value")
	host := fs.String("host", "", "SMTP host")
	port := fs.Int("port", 0, "SMTP port")
	username := fs.String("username", "", "SMTP username")
	password := fs.String("password", "", "SMTP password")
	from := fs.String("from", "", "SMTP from address")
	to := fs.String("to", "", "SMTP recipient list")
	apiToken := fs.String("api-token", "", "Pushover API token")
	userKey := fs.String("user-key", "", "Pushover user key")
	appToken := fs.String("app-token", "", "Gotify application token")
	clearSecret := fs.Bool("clear", false, "clear saved secrets for the selected channel")
	failoverEv := fs.String("failover", "", "enable or disable failover notifications")
	failbackEv := fs.String("failback", "", "enable or disable failback notifications")
	manualEv := fs.String("manual", "", "enable or disable manual-switch notifications")
	linkDownEv := fs.String("link-down", "", "enable or disable link-down notifications")
	linkUpEv := fs.String("link-up", "", "enable or disable link-up notifications")
	socket, cfgPath := clientFlags(fs)
	mode, rest := splitNotifyArgs(args)
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	mode = strings.ToLower(strings.TrimSpace(mode))

	switch mode {
	case "", "list", "status":
		return notifyShow(sock, *asJSON, "")
	case "on", "off", "true", "false", "enable", "disable", "enabled", "disabled":
		enabled, _ := parseOnOff(mode)
		var view notify.View
		if err := apiPOST(sock, "/v1/notifications", notify.Update{Enabled: &enabled}, &view); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(view)
		}
		printNotify(view)
		return 0
	case "test":
		channel := ""
		if fs.NArg() > 0 {
			channel = strings.ToLower(strings.TrimSpace(fs.Arg(0)))
			if !isNotifyChannel(channel) {
				fmt.Fprintf(os.Stderr, "unknown notification channel %q\n", channel)
				return 2
			}
		}
		return notifyTest(sock, *asJSON, channel)
	case "events":
		return notifyEvents(sock, *asJSON, notifyEventFlags{
			failover: *failoverEv, failback: *failbackEv, manual: *manualEv,
			linkDown: *linkDownEv, linkUp: *linkUpEv,
		})
	}

	if !isNotifyChannel(mode) {
		fmt.Fprintln(os.Stderr, "usage: netshift notify [list|on|off|test [channel]|events]")
		fmt.Fprintln(os.Stderr, "       netshift notify <channel> [on|off|set|test]")
		return 2
	}

	action := ""
	if fs.NArg() > 0 {
		action = strings.ToLower(strings.TrimSpace(fs.Arg(0)))
	}
	switch action {
	case "":
		return notifyShow(sock, *asJSON, mode)
	case "on", "off", "true", "false", "enable", "disable", "enabled", "disabled":
		enabled, _ := parseOnOff(action)
		upd, err := notifyChannelEnabled(mode, enabled)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		var view notify.View
		if err := apiPOST(sock, "/v1/notifications", upd, &view); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(view)
		}
		printNotify(view)
		return 0
	case "test":
		return notifyTest(sock, *asJSON, mode)
	case "set":
		upd, err := notifyChannelSet(mode, notifySetFlags{
			webhookURL: *webhookURL, botToken: *botToken, chatID: *chatID, serverURL: *serverURL,
			topic: *topic, token: *token, priority: *priority, hookURL: *hookURL, header: *header,
			host: *host, port: *port, portSet: flagWasSet(fs, "port"), username: *username, password: *password,
			from: *from, to: *to, apiToken: *apiToken, userKey: *userKey, appToken: *appToken, clear: *clearSecret,
			webhookSet: flagWasSet(fs, "webhook-url"), botTokenSet: flagWasSet(fs, "bot-token"), chatIDSet: flagWasSet(fs, "chat-id"),
			serverSet: flagWasSet(fs, "server-url"), topicSet: flagWasSet(fs, "topic"), tokenSet: flagWasSet(fs, "token"),
			prioritySet: flagWasSet(fs, "priority"), urlSet: flagWasSet(fs, "url"), headerSet: flagWasSet(fs, "header"),
			hostSet: flagWasSet(fs, "host"), usernameSet: flagWasSet(fs, "username"), passwordSet: flagWasSet(fs, "password"),
			fromSet: flagWasSet(fs, "from"), toSet: flagWasSet(fs, "to"), apiTokenSet: flagWasSet(fs, "api-token"),
			userKeySet: flagWasSet(fs, "user-key"), appTokenSet: flagWasSet(fs, "app-token"),
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 2
		}
		var view notify.View
		if err := apiPOST(sock, "/v1/notifications", upd, &view); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(view)
		}
		printNotify(view)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "usage: netshift notify %s [on|off|set|test]\n", mode)
		return 2
	}
}

func splitNotifyArgs(args []string) (string, []string) {
	flags, positionals := splitFlagsAndPositionals(args)
	mode := ""
	if len(positionals) > 0 {
		mode = positionals[0]
		positionals = positionals[1:]
	}
	return mode, append(flags, positionals...)
}

type notifyEventFlags struct {
	failover, failback, manual, linkDown, linkUp string
}

func notifyEvents(sock string, asJSON bool, flags notifyEventFlags) int {
	upd := notify.EventsUpdate{}
	changed := false
	set := func(raw string, dst **bool, name string) int {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return 0
		}
		on, ok := parseOnOff(raw)
		if !ok {
			fmt.Fprintf(os.Stderr, "%s must be on or off\n", name)
			return 2
		}
		*dst = &on
		changed = true
		return 0
	}
	if code := set(flags.failover, &upd.Failover, "failover"); code != 0 {
		return code
	}
	if code := set(flags.failback, &upd.Failback, "failback"); code != 0 {
		return code
	}
	if code := set(flags.manual, &upd.Manual, "manual"); code != 0 {
		return code
	}
	if code := set(flags.linkDown, &upd.LinkDown, "link-down"); code != 0 {
		return code
	}
	if code := set(flags.linkUp, &upd.LinkUp, "link-up"); code != 0 {
		return code
	}
	var view notify.View
	if changed {
		if err := apiPOST(sock, "/v1/notifications", notify.Update{Events: &upd}, &view); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
	} else if err := apiGET(sock, "/v1/notifications", &view); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if asJSON {
		return printJSON(view.Events)
	}
	printNotifyEvents(view)
	return 0
}

func printNotifyEvents(view notify.View) {
	printOnOff := func(name string, on bool) {
		state := "off"
		if on {
			state = "on"
		}
		fmt.Printf("event %s: %s\n", name, state)
	}
	printOnOff("failover", view.Events.Failover)
	printOnOff("failback", view.Events.Failback)
	printOnOff("manual", view.Events.Manual)
	printOnOff("link_down", view.Events.LinkDown)
	printOnOff("link_up", view.Events.LinkUp)
}

func notifyShow(sock string, asJSON bool, channel string) int {
	var view notify.View
	if err := apiGET(sock, "/v1/notifications", &view); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if asJSON {
		return printJSON(view)
	}
	if channel == "" {
		printNotify(view)
		return 0
	}
	printNotifyChannelDetail(view, channel)
	return 0
}

func notifyTest(sock string, asJSON bool, channel string) int {
	body := map[string]any{}
	if channel != "" {
		body["channel"] = channel
	}
	var resp notify.TestResponse
	if err := apiPOST(sock, "/v1/notifications/test", body, &resp); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if asJSON {
		return printJSON(resp)
	}
	if len(resp.Results) == 0 {
		fmt.Println("no notification channels were tested")
		return 0
	}
	failed := false
	for _, res := range resp.Results {
		if res.OK {
			fmt.Printf("%s: ok\n", res.Channel)
			continue
		}
		failed = true
		if res.Error != "" {
			fmt.Printf("%s: failed (%s)\n", res.Channel, res.Error)
		} else {
			fmt.Printf("%s: failed\n", res.Channel)
		}
	}
	if failed {
		return 1
	}
	return 0
}

func notifyChannelEnabled(channel string, enabled bool) (notify.Update, error) {
	switch channel {
	case "discord":
		return notify.Update{Discord: &notify.DiscordUpdate{Enabled: &enabled}}, nil
	case "telegram":
		return notify.Update{Telegram: &notify.TelegramUpdate{Enabled: &enabled}}, nil
	case "ntfy":
		return notify.Update{Ntfy: &notify.NtfyUpdate{Enabled: &enabled}}, nil
	case "webhook":
		return notify.Update{Webhook: &notify.WebhookUpdate{Enabled: &enabled}}, nil
	case "slack":
		return notify.Update{Slack: &notify.SlackUpdate{Enabled: &enabled}}, nil
	case "email":
		return notify.Update{Email: &notify.EmailUpdate{Enabled: &enabled}}, nil
	case "pushover":
		return notify.Update{Pushover: &notify.PushoverUpdate{Enabled: &enabled}}, nil
	case "gotify":
		return notify.Update{Gotify: &notify.GotifyUpdate{Enabled: &enabled}}, nil
	case "teams":
		return notify.Update{Teams: &notify.TeamsUpdate{Enabled: &enabled}}, nil
	default:
		return notify.Update{}, fmt.Errorf("unknown notification channel %q", channel)
	}
}

type notifySetFlags struct {
	webhookURL, botToken, chatID, serverURL, topic, token, priority, hookURL, header string
	host, username, password, from, to, apiToken, userKey, appToken                  string
	port                                                                             int
	portSet, clear                                                                   bool
	webhookSet, botTokenSet, chatIDSet, serverSet, topicSet, tokenSet                bool
	prioritySet, urlSet, headerSet, hostSet, usernameSet, passwordSet                bool
	fromSet, toSet, apiTokenSet, userKeySet, appTokenSet                             bool
}

func notifyChannelSet(channel string, f notifySetFlags) (notify.Update, error) {
	clear := config.ClearSecret
	switch channel {
	case "discord":
		upd := notify.DiscordUpdate{}
		if f.clear {
			upd.WebhookURL = &clear
		} else if f.webhookSet {
			upd.WebhookURL = &f.webhookURL
		}
		return notify.Update{Discord: &upd}, nil
	case "telegram":
		upd := notify.TelegramUpdate{}
		if f.clear {
			upd.BotToken = &clear
		} else if f.botTokenSet {
			upd.BotToken = &f.botToken
		}
		if f.chatIDSet {
			upd.ChatID = &f.chatID
		}
		return notify.Update{Telegram: &upd}, nil
	case "ntfy":
		upd := notify.NtfyUpdate{}
		if f.serverSet {
			upd.ServerURL = &f.serverURL
		}
		if f.topicSet {
			upd.Topic = &f.topic
		}
		if f.clear {
			upd.Token = &clear
		} else if f.tokenSet {
			upd.Token = &f.token
		}
		if f.prioritySet {
			upd.Priority = &f.priority
		}
		return notify.Update{Ntfy: &upd}, nil
	case "webhook":
		upd := notify.WebhookUpdate{}
		if f.clear {
			upd.URL = &clear
		} else if f.urlSet {
			upd.URL = &f.hookURL
		}
		if f.headerSet {
			headers := map[string]string{}
			key, value, ok := strings.Cut(f.header, ":")
			if !ok || strings.TrimSpace(key) == "" {
				return notify.Update{}, fmt.Errorf("header must be Key: Value")
			}
			headers[strings.TrimSpace(key)] = strings.TrimSpace(value)
			upd.Headers = &headers
		}
		return notify.Update{Webhook: &upd}, nil
	case "slack":
		upd := notify.SlackUpdate{}
		if f.clear {
			upd.WebhookURL = &clear
		} else if f.webhookSet {
			upd.WebhookURL = &f.webhookURL
		}
		return notify.Update{Slack: &upd}, nil
	case "email":
		upd := notify.EmailUpdate{}
		if f.hostSet {
			upd.Host = &f.host
		}
		if f.portSet {
			upd.Port = &f.port
		}
		if f.usernameSet {
			upd.Username = &f.username
		}
		if f.clear {
			upd.Password = &clear
		} else if f.passwordSet {
			upd.Password = &f.password
		}
		if f.fromSet {
			upd.From = &f.from
		}
		if f.toSet {
			upd.To = &f.to
		}
		return notify.Update{Email: &upd}, nil
	case "pushover":
		upd := notify.PushoverUpdate{}
		if f.clear {
			upd.APIToken = &clear
			upd.UserKey = &clear
		} else {
			if f.apiTokenSet {
				upd.APIToken = &f.apiToken
			}
			if f.userKeySet {
				upd.UserKey = &f.userKey
			}
		}
		if f.prioritySet {
			upd.Priority = &f.priority
		}
		return notify.Update{Pushover: &upd}, nil
	case "gotify":
		upd := notify.GotifyUpdate{}
		if f.serverSet {
			upd.ServerURL = &f.serverURL
		}
		if f.clear {
			upd.AppToken = &clear
		} else if f.appTokenSet {
			upd.AppToken = &f.appToken
		}
		if f.prioritySet {
			p := 0
			if _, err := fmt.Sscanf(f.priority, "%d", &p); err != nil {
				return notify.Update{}, fmt.Errorf("gotify priority must be an integer 0-10")
			}
			upd.Priority = &p
		}
		return notify.Update{Gotify: &upd}, nil
	case "teams":
		upd := notify.TeamsUpdate{}
		if f.clear {
			upd.WebhookURL = &clear
		} else if f.webhookSet {
			upd.WebhookURL = &f.webhookURL
		}
		return notify.Update{Teams: &upd}, nil
	default:
		return notify.Update{}, fmt.Errorf("unknown notification channel %q", channel)
	}
}

func cmdWeb(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: netshift web lang [list|auto|<code>] | netshift web trust-usb [on|off|status]")
		return 2
	}
	switch strings.ToLower(args[0]) {
	case "lang", "language":
		return cmdWebLang(args[1:])
	case "trust-usb", "trust_usb", "usb-trust":
		return cmdWebTrustUSB(args[1:])
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift web lang [list|auto|<code>] | netshift web trust-usb [on|off|status]")
		return 2
	}
}

func cmdWebTrustUSB(args []string) int {
	fs := flag.NewFlagSet("web-trust-usb", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	mode, flagArgs := splitModeAndFlags(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "status":
		var st api.TrustUSBStatus
		if err := apiGET(sock, "/v1/trust-usb", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printTrustUSB(st)
		return 0
	case "on", "enable", "true":
		return setTrustUSB(sock, true, *asJSON)
	case "off", "disable", "false":
		return setTrustUSB(sock, false, *asJSON)
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift web trust-usb [on|off|status]")
		return 2
	}
}

func setTrustUSB(sock string, enabled, asJSON bool) int {
	var st api.TrustUSBStatus
	if err := apiPOST(sock, "/v1/trust-usb", api.TrustUSBRequest{Enabled: &enabled}, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if asJSON {
		return printJSON(st)
	}
	printTrustUSB(st)
	return 0
}

func printTrustUSB(st api.TrustUSBStatus) {
	state := "off"
	if st.Enabled {
		state = "on"
	}
	fmt.Printf("passwordless USB tethering access is %s\n", state)
}

func cmdWebLang(args []string) int {
	fs := flag.NewFlagSet("web-lang", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	mode, flagArgs := splitModeAndFlags(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "status":
		var st api.WebLanguageStatus
		if err := apiGET(sock, "/v1/web-lang", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printWebLanguage(st)
		return 0
	case "list":
		var st api.WebLanguageStatus
		if err := apiGET(sock, "/v1/web-lang", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printWebLanguage(st)
		fmt.Println("supported:")
		fmt.Println("  auto  browser language, then English")
		for _, lang := range st.Languages {
			fmt.Printf("  %-4s  %s\n", lang.Code, lang.Name)
		}
		return 0
	default:
		lang := config.NormalizeWebLanguage(mode)
		if mode != "" && lang == "" && !strings.EqualFold(mode, "auto") {
			fmt.Fprintln(os.Stderr, "usage: netshift web lang [list|auto|en|he|ar|ru|es|pt|fr|de|zh]")
			return 2
		}
		if lang != "" && !config.ValidWebLanguage(lang) {
			fmt.Fprintln(os.Stderr, "usage: netshift web lang [list|auto|en|he|ar|ru|es|pt|fr|de|zh]")
			return 2
		}
		var st api.WebLanguageStatus
		if err := apiPOST(sock, "/v1/web-lang", api.WebLanguageRequest{Language: mode}, &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printWebLanguage(st)
		return 0
	}
}

func printWebLanguage(st api.WebLanguageStatus) {
	if strings.TrimSpace(st.Language) == "" {
		fmt.Println("Web UI language: auto")
		return
	}
	name := st.Language
	for _, lang := range st.Languages {
		if lang.Code == st.Language {
			name = lang.Name
			break
		}
	}
	fmt.Printf("Web UI language: %s (%s)\n", st.Language, name)
}

func cmdWebAuth(args []string) int {
	fs := flag.NewFlagSet("web-auth", flag.ContinueOnError)
	passwordStdin := fs.Bool("password-stdin", false, "read the new password from stdin")
	socket, cfgPath := clientFlags(fs)
	mode, flagArgs := splitModeAndFlags(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	if mode == "" {
		mode = "status"
	}
	sock := resolveSocket(*socket, *cfgPath)
	switch strings.ToLower(mode) {
	case "status":
		var st api.AuthStatus
		if err := apiGET(sock, "/v1/auth", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		state := "off"
		if st.Enabled {
			state = "on"
		}
		fmt.Printf("web UI password protection is %s\n", state)
		return 0
	case "set":
		password, err := readNewPassword(*passwordStdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		var st api.AuthStatus
		if err := apiPOST(sock, "/v1/auth", api.AuthUpdateRequest{Action: "set", Password: password}, &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		fmt.Println("web UI password protection is on")
		return 0
	case "disable", "off":
		var st api.AuthStatus
		if err := apiPOST(sock, "/v1/auth", api.AuthUpdateRequest{Action: "disable"}, &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		fmt.Println("web UI password protection is off")
		return 0
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift web-auth [status|set|disable]")
		return 2
	}
}

func readNewPassword(fromStdin bool) (string, error) {
	if fromStdin {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && len(line) == 0 {
			return "", fmt.Errorf("could not read password from stdin")
		}
		password := strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(password) == "" {
			return "", fmt.Errorf("password is required")
		}
		return password, nil
	}
	password, err := readPassword("New Web UI password: ")
	if err != nil {
		return "", err
	}
	confirm, err := readPassword("Confirm password: ")
	if err != nil {
		return "", err
	}
	if password != confirm {
		return "", fmt.Errorf("passwords do not match")
	}
	return password, nil
}

func splitFlagsAndPositionals(args []string) (flags, positionals []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && cliValueFlags[a] && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		positionals = append(positionals, a)
	}
	return flags, positionals
}

func splitModeAndFlags(args []string) (string, []string) {
	var mode string
	var flags []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			if i+1 < len(args) && mode == "" {
				mode = args[i+1]
			}
			break
		}
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && cliValueFlags[a] && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		if mode == "" {
			mode = a
			continue
		}
		flags = append(flags, a)
	}
	return mode, flags
}

func flagWasSet(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

func parseOnOff(mode string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "on", "true", "enable", "enabled":
		return true, true
	case "off", "false", "disable", "disabled":
		return false, true
	default:
		return false, false
	}
}

func parseIntervalSeconds(raw string) (int, error) {
	dur, err := parseFlexibleDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("interval must be a duration such as 30s")
	}
	secs := int(dur.Round(time.Second) / time.Second)
	if secs <= 0 {
		return 0, fmt.Errorf("interval must be a duration such as 30s")
	}
	return secs, nil
}

func parseFlexibleDuration(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("duration is required")
	}
	if n, err := strconv.Atoi(raw); err == nil {
		return time.Duration(n) * time.Second, nil
	}
	dur, err := time.ParseDuration(raw)
	if err != nil || dur < 0 {
		return 0, fmt.Errorf("invalid duration %q", raw)
	}
	return dur, nil
}

func parseLatencyMs(raw string) (float64, error) {
	raw = strings.TrimSpace(raw)
	if n, err := strconv.ParseFloat(raw, 64); err == nil {
		if n <= 0 {
			return 0, fmt.Errorf("latency must be > 0")
		}
		return n, nil
	}
	dur, err := time.ParseDuration(raw)
	if err != nil || dur <= 0 {
		return 0, fmt.Errorf("latency must be a duration such as 150ms")
	}
	return float64(dur) / float64(time.Millisecond), nil
}

func parseLimitFlag(raw string) (float64, string, error) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, " ", "")
	unit := "GB"
	switch {
	case strings.HasSuffix(s, "GB"):
		unit = "GB"
		s = strings.TrimSuffix(s, "GB")
	case strings.HasSuffix(s, "MB"):
		unit = "MB"
		s = strings.TrimSuffix(s, "MB")
	case strings.HasSuffix(s, "G"):
		unit = "GB"
		s = strings.TrimSuffix(s, "G")
	case strings.HasSuffix(s, "M"):
		unit = "MB"
		s = strings.TrimSuffix(s, "M")
	}
	value, err := strconv.ParseFloat(s, 64)
	if err != nil || value <= 0 {
		return 0, "", fmt.Errorf("limit must look like 5GB or 500MB")
	}
	return value, unit, nil
}

func parseCapAction(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "alert", "alert_only", "alert-only":
		return "alert_only", nil
	case "pause", "pause_failover", "pause-failover":
		return "pause_failover", nil
	default:
		return "", fmt.Errorf("action must be alert or pause")
	}
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func formatBytes(n uint64) string {
	return usage.FormatBytes(n)
}

type usageJSON struct {
	ResetAt    time.Time             `json:"reset_at"`
	Interfaces []api.InterfaceStatus `json:"interfaces"`
}

func usageView(st api.Status) usageJSON {
	return usageJSON{ResetAt: st.Usage.ResetAt, Interfaces: st.Interfaces}
}

func printCellularSaver(st api.Status) {
	state := "off"
	if st.CellularSaver.Enabled || st.EcoStandby {
		state = "on"
	}
	fmt.Printf("cellular saver is %s\n", state)
	if st.CellularSaver.IntervalSeconds > 0 {
		fmt.Printf("interval: %ds\n", st.CellularSaver.IntervalSeconds)
	}
	ifaces := st.CellularSaver.Interfaces
	if len(ifaces) == 0 && st.BackupInterface != "" {
		ifaces = []string{st.BackupInterface}
	}
	if len(ifaces) > 0 {
		fmt.Printf("interfaces: %s\n", strings.Join(ifaces, ", "))
	}
}

func printUsageStatus(st api.Status) {
	if !st.Usage.ResetAt.IsZero() {
		fmt.Printf("reset at: %s\n", st.Usage.ResetAt.Local().Format(time.RFC3339))
	}
	for _, iface := range st.Interfaces {
		role := iface.Role
		if iface.Cellular {
			role += ", cellular"
		}
		fmt.Printf("%s (%s): RX %s  TX %s  total %s\n",
			iface.Name, role, formatBytes(iface.RXBytes), formatBytes(iface.TXBytes), formatBytes(iface.TotalBytes))
	}
}

func printDataCap(st api.Status) {
	state := "off"
	if st.DataCap.Enabled {
		state = "on"
	}
	fmt.Printf("data cap is %s\n", state)
	if st.DataCap.LimitValue > 0 {
		fmt.Printf("limit: %g %s\n", st.DataCap.LimitValue, st.DataCap.LimitUnit)
	}
	if st.DataCap.Action != "" {
		fmt.Printf("action: %s\n", st.DataCap.Action)
	}
	if len(st.DataCap.Interfaces) > 0 {
		fmt.Printf("interfaces: %s\n", strings.Join(st.DataCap.Interfaces, ", "))
	}
	fmt.Printf("used: %s", formatBytes(st.DataCap.UsedBytes))
	if st.DataCap.LimitBytes > 0 {
		fmt.Printf(" / %s (%.1f%%)", formatBytes(st.DataCap.LimitBytes), st.DataCap.UsedPercent)
	}
	fmt.Println()
	reached := "no"
	if st.DataCap.Reached {
		reached = "yes"
	}
	fmt.Printf("reached: %s\n", reached)
	if st.DataCap.Override {
		fmt.Println("override: on")
	}
}

func printThresholds(th api.ThresholdsStatus) {
	if th.Profile != "" {
		fmt.Printf("profile: %s\n", th.Profile)
	}
	fmt.Printf("latency: %g ms\n", th.LatencyThresholdMs)
	fmt.Printf("loss: %g%%\n", th.PacketLossThreshold)
	fmt.Printf("interval: %s\n", th.ProbeInterval)
	fmt.Printf("cooldown: %s\n", th.Cooldown)
	fmt.Printf("recovery: %s\n", th.RecoveryWindow)
}

func cmdProfile(args []string) int {
	fs := flag.NewFlagSet("profile", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	flagArgs, positionals := splitFlagsAndPositionals(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	mode := ""
	if len(positionals) > 0 {
		mode = positionals[0]
	}
	if strings.EqualFold(mode, "set") {
		if len(positionals) < 2 {
			fmt.Fprintln(os.Stderr, "usage: netshift profile set <balanced|gaming|server>")
			return 2
		}
		var st api.Status
		if err := apiPOST(sock, "/v1/profile", api.ProfileRequest{Profile: positionals[1]}, &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st.Profile)
		}
		printProfile(st)
		return 0
	}
	if mode != "" && !strings.EqualFold(mode, "status") {
		if _, err := parseProfileName(mode); err == nil {
			var st api.Status
			if err := apiPOST(sock, "/v1/profile", api.ProfileRequest{Profile: mode}, &st); err != nil {
				fmt.Fprintf(os.Stderr, "%v\n", err)
				return 1
			}
			if *asJSON {
				return printJSON(st.Profile)
			}
			printProfile(st)
			return 0
		}
		fmt.Fprintln(os.Stderr, "usage: netshift profile [set <balanced|gaming|server>]")
		return 2
	}
	var st api.Status
	if err := apiGET(sock, "/v1/status", &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st.Profile)
	}
	printProfile(st)
	return 0
}

func parseProfileName(name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "balanced", "gaming", "server":
		return strings.ToLower(strings.TrimSpace(name)), nil
	default:
		return "", fmt.Errorf("profile must be balanced, gaming, or server")
	}
}

func printProfile(st api.Status) {
	current := st.Profile.Current
	if current == "" {
		current = st.Thresholds.Profile
	}
	fmt.Printf("profile: %s\n", current)
	presets := st.Profile.Presets
	if len(presets) == 0 {
		presets = st.Thresholds.Presets
	}
	for _, p := range presets {
		mark := " "
		if p.Name == current {
			mark = "*"
		}
		fmt.Printf("%s %s  latency %gms  loss %g%%  interval %s  cooldown %s  recovery %s\n",
			mark, p.Name, p.LatencyThresholdMs, p.PacketLossThreshold, p.ProbeInterval, p.Cooldown, p.RecoveryWindow)
	}
	printThresholds(st.Thresholds)
}

func cmdNetworkManager(args []string) int {
	fs := flag.NewFlagSet("nm", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	flagArgs, positionals := splitFlagsAndPositionals(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	mode := ""
	if len(positionals) > 0 {
		mode = positionals[0]
	}
	switch strings.ToLower(mode) {
	case "", "status":
		var st api.NetworkManagerStatus
		if err := apiGET(sock, "/v1/network-manager", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printNetworkManager(st)
		return 0
	case "mode":
		if len(positionals) < 2 {
			fmt.Fprintln(os.Stderr, "usage: netshift netmgr mode <auto|enabled|disabled>")
			return 2
		}
		return setNMMode(sock, positionals[1], *asJSON)
	case "auto", "enabled", "disabled":
		return setNMMode(sock, mode, *asJSON)
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift netmgr [status|mode <auto|enabled|disabled>]")
		return 2
	}
}

func setNMMode(sock, mode string, asJSON bool) int {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "auto", "enabled", "disabled":
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift netmgr mode <auto|enabled|disabled>")
		return 2
	}
	var st api.Status
	if err := apiPOST(sock, "/v1/network-manager", api.NetworkManagerRequest{Mode: mode}, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if asJSON {
		return printJSON(st.NetworkManager)
	}
	printNetworkManager(st.NetworkManager)
	return 0
}

type weightFlag map[string]int

func (w *weightFlag) String() string {
	if w == nil || len(*w) == 0 {
		return ""
	}
	parts := make([]string, 0, len(*w))
	for name, weight := range *w {
		parts = append(parts, fmt.Sprintf("%s=%d", name, weight))
	}
	return strings.Join(parts, ",")
}

func (w *weightFlag) Set(raw string) error {
	if *w == nil {
		*w = map[string]int{}
	}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, value, ok := strings.Cut(part, "=")
		if !ok {
			return fmt.Errorf("weight must be iface=N")
		}
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 1 {
			return fmt.Errorf("weight for %s must be an integer >= 1", name)
		}
		(*w)[strings.TrimSpace(name)] = n
	}
	return nil
}

func cmdBalance(args []string) int {
	fs := flag.NewFlagSet("balance", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	allowMetered := fs.String("allow-metered", "", "on or off")
	overflowMbps := fs.Float64("overflow-mbps", 0, "auto overflow throughput threshold")
	overflowLatency := fs.Float64("overflow-latency-ms", 0, "auto overflow latency threshold")
	cooldown := fs.Int("cooldown", 0, "auto overflow cooldown seconds")
	weights := weightFlag{}
	fs.Var(&weights, "weight", "interface weight as iface=N (repeatable)")
	fs.Var(&weights, "weights", "comma-separated iface=N weights")
	socket, cfgPath := clientFlags(fs)
	flagArgs, positionals := splitFlagsAndPositionals(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)

	mode := ""
	if len(positionals) > 0 {
		switch strings.ToLower(positionals[0]) {
		case "status":
		case "set":
			if len(positionals) < 2 {
				fmt.Fprintln(os.Stderr, "usage: netshift balance set <off|auto|on>")
				return 2
			}
			mode = positionals[1]
		case "off", "auto", "on":
			mode = positionals[0]
		default:
			fmt.Fprintln(os.Stderr, "usage: netshift balance [status|set <off|auto|on>|off|auto|on]")
			return 2
		}
	}

	req := api.LoadBalanceRequest{}
	if mode != "" {
		normalized := strings.ToLower(strings.TrimSpace(mode))
		if normalized != "off" && normalized != "auto" && normalized != "on" {
			fmt.Fprintln(os.Stderr, "mode must be off, auto, or on")
			return 2
		}
		req.Mode = &normalized
	}
	if strings.TrimSpace(*allowMetered) != "" {
		enabled, ok := parseOnOff(*allowMetered)
		if !ok {
			fmt.Fprintln(os.Stderr, "allow-metered must be on or off")
			return 2
		}
		req.AllowMetered = &enabled
	}
	if flagWasSet(fs, "overflow-mbps") {
		if *overflowMbps <= 0 {
			fmt.Fprintln(os.Stderr, "overflow-mbps must be > 0")
			return 2
		}
		req.OverflowMbps = overflowMbps
	}
	if flagWasSet(fs, "overflow-latency-ms") {
		if *overflowLatency <= 0 {
			fmt.Fprintln(os.Stderr, "overflow-latency-ms must be > 0")
			return 2
		}
		req.OverflowLatencyMs = overflowLatency
	}
	if flagWasSet(fs, "cooldown") {
		if *cooldown < 1 {
			fmt.Fprintln(os.Stderr, "cooldown must be >= 1")
			return 2
		}
		req.CooldownSec = cooldown
	}
	if len(weights) > 0 {
		copied := map[string]int{}
		for name, weight := range weights {
			copied[name] = weight
		}
		req.Weights = &copied
	}

	var st api.Status
	if req.HasUpdate() {
		if err := apiPOST(sock, "/v1/balance", req, &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
	} else if err := apiGET(sock, "/v1/status", &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st.LoadBalance)
	}
	printBalance(st.LoadBalance)
	return 0
}

func printBalance(st api.LoadBalanceStatus) {
	mode := st.Mode
	if mode == "" {
		mode = "off"
	}
	fmt.Printf("mode: %s\n", mode)
	fmt.Printf("splitting: %s\n", onOff(st.Splitting))
	fmt.Printf("allow_metered: %s\n", onOff(st.AllowMetered))
	fmt.Printf("overflow_mbps: %.1f\n", st.OverflowMbps)
	fmt.Printf("overflow_latency_ms: %.1f\n", st.OverflowLatencyMs)
	fmt.Printf("cooldown_sec: %d\n", st.CooldownSec)
	fmt.Printf("primary_mbps: %.2f\n", st.PrimaryMbps)
	fmt.Printf("primary_latency_ms: %.1f\n", st.PrimaryLatencyMs)
	if st.OverflowReason == "vpn_protect" {
		fmt.Printf("overflow: off (vpn_protect)\n")
	} else if st.OverflowActive || st.OverflowReason != "" {
		reason := st.OverflowReason
		if reason == "" {
			reason = "idle"
		}
		fmt.Printf("overflow: %s (%s)\n", onOff(st.OverflowActive), reason)
	} else {
		fmt.Printf("overflow: off\n")
	}
	if len(st.Eligible) == 0 {
		fmt.Println("eligible: none")
	} else {
		parts := make([]string, 0, len(st.Eligible))
		for _, link := range st.Eligible {
			parts = append(parts, fmt.Sprintf("%s(weight %d)", link.Name, link.Weight))
		}
		fmt.Printf("eligible: %s\n", strings.Join(parts, ", "))
	}
	if len(st.Excluded) == 0 {
		fmt.Println("excluded: none")
	} else {
		parts := make([]string, 0, len(st.Excluded))
		for _, ex := range st.Excluded {
			parts = append(parts, fmt.Sprintf("%s(%s)", ex.Name, ex.Reason))
		}
		fmt.Printf("excluded: %s\n", strings.Join(parts, ", "))
	}
	if len(st.Hops) == 0 {
		fmt.Println("hops: none")
		return
	}
	parts := make([]string, 0, len(st.Hops))
	for _, hop := range st.Hops {
		parts = append(parts, fmt.Sprintf("%s via %s weight %d", hop.Iface, hop.Gateway, hop.Weight))
	}
	fmt.Printf("hops: %s\n", strings.Join(parts, ", "))
}

func printNetworkManager(st api.NetworkManagerStatus) {
	fmt.Printf("detected: %s\n", onOff(st.Detected))
	if len(st.DetectedManagers) == 0 {
		fmt.Printf("detected_managers: none\n")
	} else {
		fmt.Printf("detected_managers: %s\n", strings.Join(st.DetectedManagers, ", "))
	}
	if st.NetplanRenderer != "" {
		fmt.Printf("netplan_renderer: %s\n", st.NetplanRenderer)
	}
	fmt.Printf("mode: %s\n", st.Mode)
	fmt.Printf("active: %s\n", onOff(st.Active))
	fmt.Printf("reconciliations: %d\n", st.Reconciliations)
	if st.LastReconcileAt != nil {
		fmt.Printf("last_reconcile_at: %s\n", st.LastReconcileAt.Local().Format(time.RFC3339))
	} else {
		fmt.Printf("last_reconcile_at: never\n")
	}
	if len(st.Interfaces) == 0 {
		fmt.Printf("interfaces: none\n")
		return
	}
	for _, iface := range st.Interfaces {
		manager := iface.Manager
		if manager == "" {
			manager = "none"
		}
		fmt.Printf("interface %s: %s\n", iface.Name, manager)
	}
}

func printNotify(view notify.View) {
	state := "off"
	if view.Enabled {
		state = "on"
	}
	fmt.Printf("notifications are %s\n", state)
	printNotifyEvents(view)
	printNotifyChannel("discord", view.Discord.Enabled, view.Discord.WebhookURLSet)
	printNotifyChannel("telegram", view.Telegram.Enabled, view.Telegram.BotTokenSet)
	printNotifyChannel("ntfy", view.Ntfy.Enabled, view.Ntfy.Topic != "" || view.Ntfy.TokenSet)
	printNotifyChannel("webhook", view.Webhook.Enabled, view.Webhook.URLSet)
	printNotifyChannel("slack", view.Slack.Enabled, view.Slack.WebhookURLSet)
	printNotifyChannel("email", view.Email.Enabled, view.Email.Host != "" && view.Email.From != "" && view.Email.To != "")
	printNotifyChannel("pushover", view.Pushover.Enabled, view.Pushover.APITokenSet && view.Pushover.UserKeySet)
	printNotifyChannel("gotify", view.Gotify.Enabled, view.Gotify.ServerURL != "" && view.Gotify.AppTokenSet)
	printNotifyChannel("teams", view.Teams.Enabled, view.Teams.WebhookURLSet)
}

func printNotifyChannelDetail(view notify.View, channel string) {
	printNotify(view)
	switch channel {
	case "discord":
		fmt.Printf("discord webhook_url: %s\n", maskedOrEmpty(view.Discord.WebhookURLSet))
	case "telegram":
		fmt.Printf("telegram bot_token: %s\n", maskedOrEmpty(view.Telegram.BotTokenSet))
		fmt.Printf("telegram chat_id: %s\n", emptyDash(view.Telegram.ChatID))
	case "ntfy":
		fmt.Printf("ntfy server_url: %s\n", emptyDash(view.Ntfy.ServerURL))
		fmt.Printf("ntfy topic: %s\n", emptyDash(view.Ntfy.Topic))
		fmt.Printf("ntfy token: %s\n", maskedOrEmpty(view.Ntfy.TokenSet))
		fmt.Printf("ntfy priority: %s\n", emptyDash(view.Ntfy.Priority))
	case "webhook":
		fmt.Printf("webhook url: %s\n", maskedOrEmpty(view.Webhook.URLSet))
		fmt.Printf("webhook headers: %s\n", maskedOrEmpty(view.Webhook.HeadersSet))
	case "slack":
		fmt.Printf("slack webhook_url: %s\n", maskedOrEmpty(view.Slack.WebhookURLSet))
	case "email":
		fmt.Printf("email host: %s\n", emptyDash(view.Email.Host))
		fmt.Printf("email port: %d\n", view.Email.Port)
		fmt.Printf("email username: %s\n", emptyDash(view.Email.Username))
		fmt.Printf("email password: %s\n", maskedOrEmpty(view.Email.PasswordSet))
		fmt.Printf("email from: %s\n", emptyDash(view.Email.From))
		fmt.Printf("email to: %s\n", emptyDash(view.Email.To))
	case "pushover":
		fmt.Printf("pushover api_token: %s\n", maskedOrEmpty(view.Pushover.APITokenSet))
		fmt.Printf("pushover user_key: %s\n", maskedOrEmpty(view.Pushover.UserKeySet))
		fmt.Printf("pushover priority: %s\n", emptyDash(view.Pushover.Priority))
	case "gotify":
		fmt.Printf("gotify server_url: %s\n", emptyDash(view.Gotify.ServerURL))
		fmt.Printf("gotify app_token: %s\n", maskedOrEmpty(view.Gotify.AppTokenSet))
		fmt.Printf("gotify priority: %d\n", view.Gotify.Priority)
	case "teams":
		fmt.Printf("teams webhook_url: %s\n", maskedOrEmpty(view.Teams.WebhookURLSet))
	}
}

func maskedOrEmpty(set bool) string {
	if set {
		return config.MaskedSecret
	}
	return "-"
}

func printNotifyChannel(name string, enabled, configured bool) {
	state := "off"
	if enabled {
		state = "on"
	}
	cfg := "not configured"
	if configured {
		cfg = "configured"
	}
	fmt.Printf("%s: %s (%s)\n", name, state, cfg)
}

func cmdInterfaces(args []string) int {
	fs := flag.NewFlagSet("interfaces", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	mode, flagArgs := splitModeAndFlags(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var view api.InterfacesResponse
	switch strings.ToLower(mode) {
	case "":
		if err := apiGET(sock, "/v1/interfaces", &view); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
	case "reorder":
		if len(fs.Args()) == 0 {
			fmt.Fprintln(os.Stderr, "usage: netshift interfaces reorder <iface1,iface2,...>")
			return 2
		}
		names := strings.Split(fs.Args()[0], ",")
		if err := apiPOST(sock, "/v1/interfaces/reorder", api.ReorderRequest{Interfaces: names}, &view); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift interfaces [reorder <iface1,iface2,...>]")
		return 2
	}
	if *asJSON {
		return printJSON(view)
	}
	printInterfaces(view)
	return 0
}

func printInterfaces(view api.InterfacesResponse) {
	fmt.Printf("active: %s\n", view.Active)
	fmt.Printf("chain: %s\n", strings.Join(view.Chain, " -> "))
	for _, iface := range view.Interfaces {
		latency := iface.Latency
		if latency == "" {
			latency = "—"
		}
		fmt.Printf("%d %s role=%s state=%s metric=%d latency=%s loss=%.1f%%\n",
			iface.Priority, iface.Name, iface.Role, iface.State, iface.Metric, latency, iface.LossPct)
	}
}

func cmdHooks(args []string) int {
	fs := flag.NewFlagSet("hooks", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	onFailover := fs.String("on-failover", "", "command to run on failover")
	onFailback := fs.String("on-failback", "", "command to run on failback")
	onDegraded := fs.String("on-degraded", "", "command to run on degraded")
	testEvent := fs.String("test", "", "dry-run a hook event")
	timeout := fs.String("timeout", "", "hook timeout such as 15s")
	socket, cfgPath := clientFlags(fs)
	mode, flagArgs := splitModeAndFlags(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	if *testEvent != "" {
		var res api.HookResult
		if err := apiPOST(sock, "/v1/hooks", api.HooksRequest{Test: *testEvent}, &res); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(res)
		}
		fmt.Printf("hook %s exit=%d duration=%dms\n%s", res.Event, res.ExitCode, res.DurationMs, res.Output)
		if res.Error != "" {
			fmt.Printf("error: %s\n", res.Error)
		}
		return 0
	}
	req := api.HooksRequest{}
	changed := false
	if enabled, ok := parseOnOff(mode); ok {
		req.Enabled = &enabled
		changed = true
	} else if mode != "" {
		fmt.Fprintln(os.Stderr, "usage: netshift hooks [on|off] [--on-failover cmd] [--on-failback cmd] [--on-degraded cmd] [--test event]")
		return 2
	}
	if flagWasSet(fs, "on-failover") {
		req.OnFailover = onFailover
		changed = true
	}
	if flagWasSet(fs, "on-failback") {
		req.OnFailback = onFailback
		changed = true
	}
	if flagWasSet(fs, "on-degraded") {
		req.OnDegraded = onDegraded
		changed = true
	}
	if flagWasSet(fs, "timeout") {
		req.Timeout = timeout
		changed = true
	}
	var view api.HooksStatus
	if changed {
		if err := apiPOST(sock, "/v1/hooks", req, &view); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
	} else if err := apiGET(sock, "/v1/hooks", &view); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(view)
	}
	state := "off"
	if view.Enabled {
		state = "on"
	}
	fmt.Printf("hooks are %s (timeout %s)\n", state, view.Timeout)
	fmt.Printf("on_failover: %s\n", emptyDash(view.OnFailover))
	fmt.Printf("on_failback: %s\n", emptyDash(view.OnFailback))
	fmt.Printf("on_degraded: %s\n", emptyDash(view.OnDegraded))
	return 0
}

func emptyDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func cmdDNS(args []string) int {
	fs := flag.NewFlagSet("dns", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	flagArgs, positionals := splitFlagsAndPositionals(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	cmd := ""
	if len(positionals) > 0 {
		cmd = strings.ToLower(positionals[0])
	}
	switch cmd {
	case "", "status":
		var st api.DNSStatus
		if err := apiGET(sock, "/v1/dns", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printDNS(st)
		return 0
	case "mode":
		if len(positionals) < 2 {
			fmt.Fprintln(os.Stderr, "usage: netshift dns mode <auto|off>")
			return 2
		}
		return setDNSMode(sock, positionals[1], *asJSON)
	case "auto", "off":
		return setDNSMode(sock, cmd, *asJSON)
	case "flush":
		var st api.DNSStatus
		if err := apiPOST(sock, "/v1/dns", api.DNSRequest{Action: "flush"}, &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printDNS(st)
		return 0
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift dns [status|mode <auto|off>|flush]")
		return 2
	}
}

func setDNSMode(sock, mode string, asJSON bool) int {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "auto", "off":
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift dns mode <auto|off>")
		return 2
	}
	var st api.DNSStatus
	if err := apiPOST(sock, "/v1/dns", api.DNSRequest{Mode: mode}, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if asJSON {
		return printJSON(st)
	}
	printDNS(st)
	return 0
}

func printDNS(st api.DNSStatus) {
	mode := st.Mode
	if mode == "" {
		mode = "auto"
	}
	fmt.Printf("mode: %s\n", mode)
	fmt.Printf("backend: %s\n", emptyDash(st.Backend))
	fmt.Printf("active_interface: %s\n", emptyDash(st.ActiveInterface))
	fmt.Printf("servers: %s\n", emptyDash(strings.Join(st.Servers, ", ")))
	fmt.Printf("healthy: %s\n", onOff(st.Healthy))
	fmt.Printf("fallback_active: %s\n", onOff(st.FallbackActive))
	if !st.LastSyncAt.IsZero() {
		fmt.Printf("last_sync_at: %s\n", st.LastSyncAt.Local().Format(time.RFC3339))
	}
	if st.LastError != "" {
		fmt.Printf("last_error: %s\n", st.LastError)
	}
}

func cmdConntrack(args []string) int {
	fs := flag.NewFlagSet("conntrack", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	flagArgs, positionals := splitFlagsAndPositionals(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	cmd := ""
	if len(positionals) > 0 {
		cmd = strings.ToLower(positionals[0])
	}
	switch cmd {
	case "", "status":
		var st api.ConntrackStatus
		if err := apiGET(sock, "/v1/conntrack", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printConntrack(st)
		return 0
	case "mode":
		if len(positionals) < 2 {
			fmt.Fprintln(os.Stderr, "usage: netshift conntrack mode <auto|off>")
			return 2
		}
		return setConntrackMode(sock, positionals[1], *asJSON)
	case "auto", "off":
		return setConntrackMode(sock, cmd, *asJSON)
	case "flush":
		var st api.ConntrackStatus
		if err := apiPOST(sock, "/v1/conntrack", api.ConntrackRequest{Action: "flush"}, &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printConntrack(st)
		return 0
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift conntrack [status|mode <auto|off>|flush]")
		return 2
	}
}

func setConntrackMode(sock, mode string, asJSON bool) int {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "auto", "off":
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift conntrack mode <auto|off>")
		return 2
	}
	var st api.ConntrackStatus
	if err := apiPOST(sock, "/v1/conntrack", api.ConntrackRequest{Mode: mode}, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if asJSON {
		return printJSON(st)
	}
	printConntrack(st)
	return 0
}

func printConntrack(st api.ConntrackStatus) {
	mode := st.Mode
	if mode == "" {
		mode = "auto"
	}
	fmt.Printf("mode: %s\n", mode)
	fmt.Printf("available: %s\n", onOff(st.Available))
	fmt.Printf("detected_bridges: %s\n", emptyDash(strings.Join(st.DetectedBridges, ", ")))
	if st.LastFlushAt != nil && !st.LastFlushAt.IsZero() {
		fmt.Printf("last_flush_at: %s\n", st.LastFlushAt.Local().Format(time.RFC3339))
	}
	if st.LastFlushIP != "" {
		fmt.Printf("last_flush_ip: %s\n", st.LastFlushIP)
	}
	fmt.Printf("last_flushed_count: %d\n", st.LastFlushedCount)
	if st.LastError != "" {
		fmt.Printf("last_error: %s\n", st.LastError)
	}
}

func cmdIPv6(args []string) int {
	fs := flag.NewFlagSet("ipv6", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	flagArgs, positionals := splitFlagsAndPositionals(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	cmd := ""
	if len(positionals) > 0 {
		cmd = strings.ToLower(positionals[0])
	}
	switch cmd {
	case "", "status":
		var st api.IPv6Status
		if err := apiGET(sock, "/v1/ipv6", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printIPv6(st)
		return 0
	case "mode":
		if len(positionals) < 2 {
			fmt.Fprintln(os.Stderr, "usage: netshift ipv6 mode <auto|off>")
			return 2
		}
		return setIPv6Mode(sock, positionals[1], *asJSON)
	case "auto", "off":
		return setIPv6Mode(sock, cmd, *asJSON)
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift ipv6 [status|mode <auto|off>]")
		return 2
	}
}

func setIPv6Mode(sock, mode string, asJSON bool) int {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "auto", "off":
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift ipv6 mode <auto|off>")
		return 2
	}
	var st api.IPv6Status
	if err := apiPOST(sock, "/v1/ipv6", api.IPv6Request{Mode: mode}, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if asJSON {
		return printJSON(st)
	}
	printIPv6(st)
	return 0
}

func printIPv6(st api.IPv6Status) {
	mode := st.Mode
	if mode == "" {
		mode = "auto"
	}
	fmt.Printf("mode: %s\n", mode)
	fmt.Printf("available: %s\n", onOff(st.Available))
	if len(st.Interfaces) == 0 {
		fmt.Println("interfaces: none")
		return
	}
	for _, iface := range st.Interfaces {
		state := "none"
		if iface.Suppressed {
			state = "suppressed"
		} else if iface.DefaultActive {
			state = "active"
		}
		fmt.Printf("interface: %s  addr=%s  gw=%s  default=%s\n",
			iface.Name, emptyDash(iface.Address), emptyDash(iface.Gateway), state)
	}
}

func cmdSpeedtest(args []string) int {
	fs := flag.NewFlagSet("speedtest", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	mode, flagArgs := splitModeAndFlags(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	if mode == "" {
		var view api.SpeedtestResponse
		if err := apiGET(sock, "/v1/speedtest", &view); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(view)
		}
		printSpeedtestStatus(view)
		return 0
	}
	var res api.SpeedtestResult
	if err := apiPOST(sock, "/v1/speedtest", api.SpeedtestRequest{Interface: mode}, &res); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(res)
	}
	printSpeedtestResult(res)
	return 0
}

func printSpeedtestStatus(view api.SpeedtestResponse) {
	if view.Running {
		fmt.Println("speedtest running")
	}
	if len(view.Results) == 0 {
		fmt.Println("no speedtest results")
		return
	}
	for _, res := range view.Results {
		printSpeedtestResult(res)
	}
}

func printSpeedtestResult(res api.SpeedtestResult) {
	fmt.Printf("%s ping=%.1fms down=%.2f Mbps up=%.2f Mbps duration=%dms\n",
		res.Interface, res.PingMs, res.DownloadMbps, res.UploadMbps, res.DurationMs)
	if res.Warning != "" {
		fmt.Printf("warning: %s\n", res.Warning)
	}
	if res.Error != "" {
		fmt.Printf("error: %s\n", res.Error)
	}
}

func cmdIntegrations(args []string) int {
	fs := flag.NewFlagSet("integrations", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var view api.IntegrationsStatus
	if err := apiGET(sock, "/v1/integrations", &view); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(view)
	}
	fmt.Printf("prometheus: %s (%s)\n", onOff(view.PrometheusEnabled), view.PrometheusURL)
	fmt.Printf("home assistant: %s\n", view.HomeAssistantURL)
	if view.HomeAssistantYAML != "" {
		fmt.Println(view.HomeAssistantYAML)
	}
	return 0
}

func cmdVPN(args []string) int {
	fs := flag.NewFlagSet("vpn", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	flagArgs, positionals := splitFlagsAndPositionals(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	mode := ""
	if len(positionals) > 0 {
		mode = positionals[0]
	}
	switch strings.ToLower(mode) {
	case "", "status":
		var st api.VPNStatus
		if err := apiGET(sock, "/v1/vpn", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printVPN(st)
		return 0
	case "mode":
		if len(positionals) < 2 {
			fmt.Fprintln(os.Stderr, "usage: netshift vpn mode <auto|protect|off>")
			return 2
		}
		return setVPNMode(sock, positionals[1], *asJSON)
	case "auto", "protect", "off":
		return setVPNMode(sock, mode, *asJSON)
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift vpn [status|mode <auto|protect|off>]")
		return 2
	}
}

func setVPNMode(sock, mode string, asJSON bool) int {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "auto", "protect", "off":
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift vpn mode <auto|protect|off>")
		return 2
	}
	var st api.Status
	if err := apiPOST(sock, "/v1/vpn", api.VPNRequest{Mode: mode}, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if asJSON {
		return printJSON(st.VPN)
	}
	printVPN(st.VPN)
	return 0
}

func printVPN(st api.VPNStatus) {
	mode := st.Mode
	if mode == "" {
		mode = "auto"
	}
	fmt.Printf("mode: %s\n", mode)
	fmt.Printf("protection: %s\n", st.Protection)
	fmt.Printf("full_tunnel: %s\n", onOff(st.FullTunnel))
	fmt.Printf("overlay_only: %s\n", onOff(st.OverlayOnly))
	fmt.Printf("pause_ecmp: %s\n", onOff(st.PauseECMP))
	if st.Reason != "" {
		fmt.Printf("reason: %s\n", st.Reason)
	}
	if len(st.Interfaces) == 0 {
		fmt.Println("interfaces: none detected")
	} else {
		for _, iface := range st.Interfaces {
			up := "down"
			if iface.Up {
				up = "up"
			}
			fmt.Printf("interface: %s  kind=%s  path=%s  %s\n", iface.Name, iface.Kind, iface.Path, up)
		}
	}
	if len(st.Endpoints) == 0 {
		fmt.Println("endpoints: none")
		return
	}
	for _, ep := range st.Endpoints {
		migrated := ""
		if ep.Migrated {
			migrated = "  migrated"
		}
		fmt.Printf("endpoint: %s via %s gw %s%s\n", ep.Dest, ep.Iface, ep.Gateway, migrated)
	}
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

func rpFilterNeedsStatus(rp api.RPFilterStatus) bool {
	if rp.LastError != "" || (!rp.Healthy && rp.Mode != "") {
		return true
	}
	for _, iface := range rp.Interfaces {
		if iface.Adjusted || iface.Effective == 1 {
			return true
		}
	}
	return false
}

func cmdRPFilter(args []string) int {
	fs := flag.NewFlagSet("rpfilter", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	flagArgs, positionals := splitFlagsAndPositionals(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	cmd := ""
	if len(positionals) > 0 {
		cmd = strings.ToLower(positionals[0])
	}
	switch cmd {
	case "", "status":
		var st api.RPFilterStatus
		if err := apiGET(sock, "/v1/rpfilter", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printRPFilter(st)
		return 0
	case "mode":
		if len(positionals) < 2 {
			fmt.Fprintln(os.Stderr, "usage: netshift rpfilter mode <auto|off>")
			return 2
		}
		return setRPFilterMode(sock, positionals[1], *asJSON)
	case "auto", "off":
		return setRPFilterMode(sock, cmd, *asJSON)
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift rpfilter [status|mode <auto|off>]")
		return 2
	}
}

func setRPFilterMode(sock, mode string, asJSON bool) int {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "auto", "off":
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift rpfilter mode <auto|off>")
		return 2
	}
	var st api.RPFilterStatus
	if err := apiPOST(sock, "/v1/rpfilter", api.RPFilterRequest{Mode: mode}, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if asJSON {
		return printJSON(st)
	}
	printRPFilter(st)
	return 0
}

func printRPFilter(st api.RPFilterStatus) {
	mode := st.Mode
	if mode == "" {
		mode = "auto"
	}
	fmt.Printf("mode: %s\n", mode)
	fmt.Printf("all: %d\n", st.All)
	fmt.Printf("healthy: %s\n", onOff(st.Healthy))
	if len(st.Interfaces) == 0 {
		fmt.Println("interfaces: none")
	}
	for _, iface := range st.Interfaces {
		adj := ""
		if iface.Adjusted {
			adj = " adjusted"
		}
		fmt.Printf("interface: %s  value=%d  effective=%d%s\n", iface.Name, iface.Value, iface.Effective, adj)
	}
	if st.LastError != "" {
		fmt.Printf("last_error: %s\n", st.LastError)
	}
}

func cmdRecovery(args []string) int {
	fs := flag.NewFlagSet("recovery", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	after := fs.String("after", "", "stall threshold, such as 30s")
	cooldown := fs.String("cooldown", "", "cooldown between attempts, such as 120s")
	scope := fs.String("scope", "", "usb or all")
	maxAttempts := fs.Int("max-attempts", 0, "max consecutive recovery attempts")
	hook := fs.String("hook", "", "optional recovery hook command")
	socket, cfgPath := clientFlags(fs)
	flagArgs, positionals := splitFlagsAndPositionals(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	cmd := ""
	if len(positionals) > 0 {
		cmd = strings.ToLower(positionals[0])
	}
	req := api.RecoveryRequest{}
	switch cmd {
	case "", "status":
		var st api.RecoveryStatus
		if err := apiGET(sock, "/v1/recovery", &st); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if *asJSON {
			return printJSON(st)
		}
		printRecovery(st)
		return 0
	case "enable", "on":
		enabled := true
		req.Enabled = &enabled
	case "disable", "off":
		enabled := false
		req.Enabled = &enabled
	case "set":
	case "trigger":
		if len(positionals) < 2 {
			fmt.Fprintln(os.Stderr, "usage: netshift recovery trigger <iface>")
			return 2
		}
		req.Trigger = positionals[1]
	default:
		fmt.Fprintln(os.Stderr, "usage: netshift recovery [status|enable|disable|set|trigger <iface>] [--after 30s] [--cooldown 120s] [--scope usb|all] [--max-attempts N] [--hook cmd]")
		return 2
	}
	if flagWasSet(fs, "after") {
		req.After = after
	}
	if flagWasSet(fs, "cooldown") {
		req.Cooldown = cooldown
	}
	if flagWasSet(fs, "scope") {
		req.Scope = scope
	}
	if flagWasSet(fs, "max-attempts") {
		req.MaxAttempts = maxAttempts
	}
	if flagWasSet(fs, "hook") {
		req.HookCommand = hook
	}
	if cmd == "set" && !req.HasUpdate() {
		fmt.Fprintln(os.Stderr, "usage: netshift recovery set [--after 30s] [--cooldown 120s] [--scope usb|all] [--max-attempts N] [--hook cmd]")
		return 2
	}
	var st api.RecoveryStatus
	if err := apiPOST(sock, "/v1/recovery", req, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st)
	}
	printRecovery(st)
	return 0
}

func printRecovery(st api.RecoveryStatus) {
	fmt.Printf("enabled: %s\n", onOff(st.Enabled))
	fmt.Printf("after: %s\n", emptyDash(st.After))
	fmt.Printf("cooldown: %s\n", emptyDash(st.Cooldown))
	fmt.Printf("scope: %s\n", emptyDash(st.Scope))
	fmt.Printf("max_attempts: %d\n", st.MaxAttempts)
	if st.HookCommand != "" {
		fmt.Printf("hook: %s\n", st.HookCommand)
	}
	if len(st.Links) == 0 {
		fmt.Println("interfaces: none")
	}
	for _, link := range st.Links {
		fmt.Printf("interface: %s  state=%s  attempts=%d", link.Name, emptyDash(link.State), link.ConsecutiveAttempts)
		if link.LastStep != "" {
			fmt.Printf("  last_step=%s", link.LastStep)
		}
		if link.LastResult != "" {
			fmt.Printf("  last_result=%s", link.LastResult)
		}
		if link.Reason != "" {
			fmt.Printf("  reason=%s", link.Reason)
		}
		if link.NextEligibleAt != nil {
			fmt.Printf("  next=%s", link.NextEligibleAt.Local().Format(time.RFC3339))
		}
		fmt.Println()
	}
	for _, ev := range st.Events {
		fmt.Printf("event: %s  %s  %s", ev.Time.Local().Format(time.RFC3339), ev.Iface, ev.Result)
		if ev.Step != "" {
			fmt.Printf("  step=%s", ev.Step)
		}
		if ev.Reason != "" {
			fmt.Printf("  %s", ev.Reason)
		}
		fmt.Println()
	}
}

func cmdDoctor(args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var rep api.DoctorReport
	if err := apiGET(sock, "/v1/doctor", &rep); err != nil {
		rep = localDoctor(*cfgPath, sock, err)
	}
	if *asJSON {
		if code := printJSON(rep); code != 0 {
			return code
		}
	} else {
		printDoctor(rep)
	}
	if !rep.OK || rep.Failed > 0 {
		return 1
	}
	return 0
}

func localDoctor(cfgPath, sock string, daemonErr error) api.DoctorReport {
	cfg, loadErr := config.Load(cfgPath)
	wans := []string{}
	listen := ""
	if loadErr == nil {
		wans = cfg.ChainNames()
		listen = cfg.Web.Listen
		if sock == "" {
			sock = cfg.API.Socket
		}
	}
	rp := rpfilter.New().Status(wans)
	st := api.Status{WebListen: listen}
	rep := doctor.Run(doctor.Input{
		ConfigPath:      cfgPath,
		SocketPath:      sock,
		DaemonReachable: false,
		DaemonError:     daemonErr.Error(),
		Status:          st,
		RPFilter:        rp,
		Firewall:        doctor.DetectFirewall(doctor.Runner{}),
	})
	out := api.DoctorReport{OK: rep.OK, Passed: rep.Passed, Warned: rep.Warned, Failed: rep.Failed}
	for _, c := range rep.Checks {
		out.Checks = append(out.Checks, api.DoctorCheck{ID: c.ID, Name: c.Name, Status: c.Status, Detail: c.Detail, Hint: c.Hint})
	}
	return out
}

func printDoctor(rep api.DoctorReport) {
	for _, c := range rep.Checks {
		fmt.Printf("%s  %s  %s\n", c.Status, c.Name, c.Detail)
		if c.Hint != "" && c.Status != "PASS" {
			fmt.Printf("      hint: %s\n", c.Hint)
		}
	}
	fmt.Printf("summary: %d passed, %d warned, %d failed\n", rep.Passed, rep.Warned, rep.Failed)
}
