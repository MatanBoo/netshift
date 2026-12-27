package web

import (
	"context"
	"log/slog"
	"math"
	"math/rand"
	"sync"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/history"
	"github.com/MatanBoo/netshift/internal/notify"
)

// DemoController is a live dual-WAN stand-in used for UI previews and tests.
type DemoController struct {
	mu             sync.Mutex
	startedAt      time.Time
	mode           string
	active         string
	autoDHCP       bool
	ecoStandby     bool
	ecoInterfaces  []string
	ecoIntervalSec int
	primary        []api.ProbeSample
	backup         []api.ProbeSample
	history        []history.Event
	rng            *rand.Rand
	notify         *notify.Manager
	usageReset     time.Time
	primaryRX      uint64
	primaryTX      uint64
	backupRX       uint64
	backupTX       uint64
	dataCap        api.DataCapStatus
	thresholds     api.ThresholdsStatus
	testUntil      time.Time
	testTimer      *time.Timer
	authEnabled    bool
	passwordHash   string
	sessions       map[string]time.Time
	chain          []string
	wlan           []api.ProbeSample
	wlanRX         uint64
	wlanTX         uint64
	hooks          api.HooksStatus
	dnsMode        string
	dnsFallback    bool
	dnsFlushed     bool
	speed          api.SpeedtestResponse
	prometheusOn   bool
	profile        string
	nmMode         string
	nmDetected     bool
	nmReconcile    uint64
	nmLast         time.Time
	balance        api.LoadBalanceStatus
	webLanguage    string
	vpnMode        string
	ctMode         string
	ctFlushed      bool
	ctLastIP       string
	ctLastCount    int
	ipv6Mode       string
	rpMode         string
	recovery       api.RecoveryStatus
	demoYAML       string
	demoPrevYAML   string
	demoPending    bool
	demoDeadline   time.Time
	demoTimeout    int
	demoTimer      *time.Timer
}

func NewDemoController() *DemoController {
	now := time.Now().UTC()
	d := &DemoController{
		startedAt:      now.Add(-3*time.Hour - 12*time.Minute),
		mode:           "auto",
		active:         "eth0",
		autoDHCP:       true,
		ecoStandby:     true,
		ecoInterfaces:  []string{"usb0"},
		ecoIntervalSec: 30,
		rng:            rand.New(rand.NewSource(now.UnixNano())),
		notify:         notify.NewManager(config.Defaults().Notifications, slog.Default()),
		usageReset:     now.Add(-26 * time.Hour),
		primaryRX:      18_874_368_000,
		primaryTX:      4_294_967_296,
		backupRX:       1_610_612_736,
		backupTX:       402_653_184,
		dataCap: api.DataCapStatus{
			Enabled: false, LimitValue: 20, LimitUnit: "GB", LimitBytes: 20 * 1024 * 1024 * 1024,
			Interfaces: []string{"usb0"}, Action: "alert_only",
		},
		thresholds: api.ThresholdsStatus{
			LatencyThresholdMs: 150, PacketLossThreshold: 20, ProbeInterval: "2s", Cooldown: "30s", RecoveryWindow: "60s",
		},
		sessions:     map[string]time.Time{},
		chain:        []string{"eth0", "wlan0", "usb0"},
		wlanRX:       2_147_483_648,
		wlanTX:       536_870_912,
		hooks:        api.HooksStatus{Enabled: true, Timeout: "15s", OnFailover: "logger -t netshift failover", OnFailback: "logger -t netshift failback"},
		dnsMode:      "auto",
		speed:        api.SpeedtestResponse{Results: map[string]api.SpeedtestResult{}},
		prometheusOn: true,
		profile:      "balanced",
		nmMode:       "auto",
		nmDetected:   true,
		vpnMode:      "auto",
		ctMode:       "auto",
		ipv6Mode:     "auto",
		rpMode:       "auto",
		recovery: api.RecoveryStatus{
			Enabled: true, After: "30s", Cooldown: "120s", MaxAttempts: 5, Scope: "usb",
			Links: []api.RecoveryLinkStatus{{Name: "usb0", State: "idle", USB: true}},
		},
		balance: api.LoadBalanceStatus{
			Mode: "off", OverflowMbps: 40, OverflowLatencyMs: 80, CooldownSec: 30,
			Weights:  map[string]int{"eth0": 1, "wlan0": 1, "usb0": 1},
			Eligible: []api.LoadBalanceLink{{Name: "eth0", Weight: 1}, {Name: "wlan0", Weight: 1}},
			Excluded: []api.LoadBalanceExclusion{{Name: "usb0", Reason: "cellular_saver"}},
		},
	}
	d.seed(now)
	return d
}

func (d *DemoController) seed(now time.Time) {
	d.primary = make([]api.ProbeSample, 0, 48)
	d.wlan = make([]api.ProbeSample, 0, 48)
	d.backup = make([]api.ProbeSample, 0, 48)
	for i := 47; i >= 0; i-- {
		t := now.Add(-time.Duration(i) * 2 * time.Second)
		d.primary = append(d.primary, api.ProbeSample{
			Time:      t,
			Success:   true,
			LatencyMs: 17 + 4*math.Sin(float64(47-i)/5) + float64((47-i)%3),
		})
		d.wlan = append(d.wlan, api.ProbeSample{
			Time:      t,
			Success:   true,
			LatencyMs: 28 + 5*math.Sin(float64(47-i)/6) + float64((47-i)%2),
		})
		ok := i != 19 && i != 18
		lat := 41 + 7*math.Sin(float64(47-i)/4) + float64((47-i)%4)
		if !ok {
			lat = 0
		}
		d.backup = append(d.backup, api.ProbeSample{Time: t, Success: ok, LatencyMs: lat})
	}

	failAt := now.Add(-96 * time.Minute)
	recoverAt := now.Add(-71 * time.Minute)
	d.history = []history.Event{
		{
			Time:   failAt,
			From:   "eth0",
			To:     "usb0",
			Reason: "eth0 link down",
			Mode:   "auto",
			Primary: history.Metrics{
				State: "down", LossPct: 100, AvgLatency: "0s", P95Latency: "0s",
			},
			Backup: history.Metrics{
				State: "up", LossPct: 0, AvgLatency: "44ms", P95Latency: "61ms", LinkUp: true, HasIP: true, HasGateway: true,
			},
		},
		{
			Time:   recoverAt,
			From:   "usb0",
			To:     "eth0",
			Reason: "primary recovered and remained healthy for recovery window",
			Mode:   "auto",
			Primary: history.Metrics{
				State: "up", LossPct: 0, AvgLatency: "18ms", P95Latency: "24ms", LinkUp: true, HasIP: true, HasGateway: true,
			},
			Backup: history.Metrics{
				State: "up", LossPct: 2.1, AvgLatency: "46ms", P95Latency: "68ms", LinkUp: true, HasIP: true, HasGateway: true,
			},
		},
	}
}

func (d *DemoController) tickLocked(now time.Time) {
	d.primaryRX += uint64(80_000 + d.rng.Intn(40_000))
	d.primaryTX += uint64(20_000 + d.rng.Intn(12_000))
	d.wlanRX += uint64(20_000 + d.rng.Intn(10_000))
	d.wlanTX += uint64(6_000 + d.rng.Intn(4_000))
	d.backupRX += uint64(8_000 + d.rng.Intn(6_000))
	d.backupTX += uint64(2_000 + d.rng.Intn(2_000))
	d.primary = appendSample(d.primary, api.ProbeSample{
		Time: now, Success: true, LatencyMs: 16 + d.rng.Float64()*8,
	})
	d.wlan = appendSample(d.wlan, api.ProbeSample{
		Time: now, Success: true, LatencyMs: 26 + d.rng.Float64()*10,
	})
	ok := d.rng.Float64() > 0.04
	lat := 0.0
	if ok {
		lat = 38 + d.rng.Float64()*16
	}
	d.backup = appendSample(d.backup, api.ProbeSample{Time: now, Success: ok, LatencyMs: lat})
}

func appendSample(buf []api.ProbeSample, s api.ProbeSample) []api.ProbeSample {
	buf = append(buf, s)
	if len(buf) > 60 {
		buf = append([]api.ProbeSample(nil), buf[len(buf)-60:]...)
	}
	return buf
}

func (d *DemoController) Status() api.Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now().UTC()
	if len(d.primary) == 0 || now.Sub(d.primary[len(d.primary)-1].Time) >= 1500*time.Millisecond {
		d.tickLocked(now)
	}
	uptime := now.Sub(d.startedAt)
	role := d.demoRoleLocked(d.active)
	st := api.Status{
		Mode:            d.mode,
		Active:          d.active,
		ActiveRole:      role,
		Uptime:          uptime.Truncate(time.Second).String(),
		UptimeSec:       uptime.Seconds(),
		WebListen:       "127.0.0.1:8080",
		AutoDHCP:        d.autoDHCP,
		BackupInterface: "usb0",
		EcoStandby:      d.ecoStandby,
		CellularSaver: api.CellularSaverStatus{
			Enabled:         d.ecoStandby,
			Interfaces:      append([]string(nil), d.ecoInterfaces...),
			IntervalSeconds: d.ecoIntervalSec,
		},
		BackupProbeInterval: demoBackupInterval(d.ecoStandby, d.active, d.ecoIntervalSec),
		Interfaces:          d.demoInterfacesLocked(),
		Usage:               api.UsageStatus{ResetAt: d.usageReset},
		DataCap:             d.dataCapViewLocked(),
		Thresholds:          d.thresholds,
		Auth:                api.AuthStatus{Enabled: d.authEnabled},
		WebAuth:             d.authEnabled,
		Profile:             d.profileStatusLocked(),
		NetworkManager:      d.nmStatusLocked(),
		LoadBalance:         d.balanceViewLocked(),
		VPN:                 d.vpnStatusLocked(),
		Conntrack:           d.conntrackStatusLocked(),
		IPv6:                d.ipv6StatusLocked(),
		RPFilter:            d.rpfilterStatusLocked(),
		Recovery:            d.recoveryStatusLocked(),
		WebLanguage:         d.webLanguage,
		ConfigApply:         d.demoApplyStatusLocked(),
	}
	st.Thresholds.Profile = st.Profile.Current
	st.Thresholds.Presets = st.Profile.Presets
	st.Hooks = d.hooks
	st.DNS = d.dnsStatusLocked()
	st.Speedtest = d.speed
	st.Integrations = d.Integrations()
	if d.testUntil.After(now) {
		st.Mode = "test"
		st.FailoverTest = api.FailoverTestStatus{Running: true, RemainingSeconds: d.testUntil.Sub(now).Seconds(), Until: d.testUntil}
	}
	if n := len(d.history); n > 0 {
		ev := d.history[n-1]
		st.LastSwitch = &api.LastSwitch{Time: ev.Time, From: ev.From, To: ev.To, Reason: ev.Reason, Mode: ev.Mode}
	}
	return st
}

func demoIface(name, role, addr, gw string, samples []api.ProbeSample, loss float64) api.InterfaceStatus {
	st := api.InterfaceStatus{
		Name:       name,
		Role:       role,
		State:      "up",
		LossPct:    loss,
		LinkUp:     true,
		HasIP:      true,
		HasGateway: true,
		Address:    addr,
		Gateway:    gw,
		Samples:    append([]api.ProbeSample(nil), samples...),
	}
	var sum float64
	var n int
	var vals []float64
	for _, s := range samples {
		if s.Success {
			sum += s.LatencyMs
			n++
			vals = append(vals, s.LatencyMs)
		}
	}
	if n > 0 {
		avg := sum / float64(n)
		st.AvgLatency = formatMs(avg)
		st.P95Latency = formatMs(percentile(vals, 95))
	}
	if last := samples[len(samples)-1]; last.Success {
		st.CurrentLatency = formatMs(last.LatencyMs)
		st.CurrentLatencyMs = last.LatencyMs
	}
	if loss > 20 {
		st.State = "degraded"
	}
	return st
}

func formatMs(v float64) string {
	return time.Duration(v * float64(time.Millisecond)).Round(100 * time.Microsecond).String()
}

func percentile(vals []float64, p int) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	for i := 0; i < len(cp); i++ {
		for j := i + 1; j < len(cp); j++ {
			if cp[j] < cp[i] {
				cp[i], cp[j] = cp[j], cp[i]
			}
		}
	}
	rank := (p*len(cp) + 99) / 100
	if rank < 1 {
		rank = 1
	}
	if rank > len(cp) {
		rank = len(cp)
	}
	return cp[rank-1]
}

func (d *DemoController) Switch(target string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	to := d.resolveDemoTargetLocked(target)
	from := d.active
	d.mode = "manual"
	d.active = to
	if from != to {
		d.history = append(d.history, history.Event{
			Time: time.Now().UTC(), From: from, To: to, Reason: "manual override", Mode: "manual",
			Primary: history.Metrics{State: "up", LinkUp: true, HasIP: true, HasGateway: true, AvgLatency: "18ms", P95Latency: "24ms"},
			Backup:  history.Metrics{State: "up", LinkUp: true, HasIP: true, HasGateway: true, AvgLatency: "46ms", P95Latency: "68ms"},
		})
	}
	return nil
}

func (d *DemoController) Auto() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.mode = "auto"
	return nil
}

func (d *DemoController) Notifications() notify.View {
	return d.notify.View()
}

func (d *DemoController) UpdateNotifications(upd notify.Update) (notify.View, error) {
	next, err := d.notify.Apply(upd)
	if err != nil {
		return notify.View{}, err
	}
	view := notify.PublicView(next)
	view.Persisted = true
	return view, nil
}

func (d *DemoController) TestNotifications(ctx context.Context, channel string) notify.TestResponse {
	return d.notify.Test(ctx, channel)
}

func (d *DemoController) SetAutoDHCP(enabled bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.autoDHCP = enabled
	return nil
}

func (d *DemoController) UpdateEcoStandby(req api.EcoStandbyRequest) error {
	if !req.HasUpdate() {
		return errEcoStandbyRequired
	}
	if req.IntervalSeconds != nil && (*req.IntervalSeconds < 5 || *req.IntervalSeconds > 300) {
		return errEcoInterval
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if req.Enabled != nil {
		d.ecoStandby = *req.Enabled
	}
	if req.Interfaces != nil {
		d.ecoInterfaces = append([]string(nil), (*req.Interfaces)...)
	}
	if req.IntervalSeconds != nil {
		d.ecoIntervalSec = *req.IntervalSeconds
	}
	return nil
}

var (
	errEcoStandbyRequired = errString("enabled, interfaces, or interval_seconds is required")
	errEcoInterval        = errString("interval_seconds must be between 5 and 300")
)

type errString string

func (e errString) Error() string { return string(e) }

func demoBackupInterval(eco bool, active string, seconds int) string {
	if eco && active != "usb0" {
		if seconds <= 0 {
			seconds = 30
		}
		return (time.Duration(seconds) * time.Second).String()
	}
	return "2s"
}

func (d *DemoController) History(limit int) any {
	d.mu.Lock()
	defer d.mu.Unlock()
	if limit <= 0 || limit > len(d.history) {
		limit = len(d.history)
	}
	start := len(d.history) - limit
	out := make([]history.Event, limit)
	copy(out, d.history[start:])
	return out
}

func DemoWebConfig() config.WebConfig {
	return config.WebConfig{Enabled: true, Listen: "127.0.0.1:8080"}
}
