package speedtest

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	DefaultDuration = 8 * time.Second
	MaxDuration     = 10 * time.Second
	MaxBytes        = 25 << 20 // 25 MiB per direction
	DefaultDownURL  = "https://speed.cloudflare.com/__down?bytes=25000000"
	DefaultUpURL    = "https://speed.cloudflare.com/__up"
)

// Result is the latest speedtest outcome for one interface.
type Result struct {
	Interface     string    `json:"interface"`
	DownloadMbps  float64   `json:"download_mbps"`
	UploadMbps    float64   `json:"upload_mbps"`
	PingMs        float64   `json:"ping_ms"`
	DownloadBytes int64     `json:"download_bytes"`
	UploadBytes   int64     `json:"upload_bytes"`
	DurationMs    int64     `json:"duration_ms"`
	StartedAt     time.Time `json:"started_at"`
	FinishedAt    time.Time `json:"finished_at,omitempty"`
	Running       bool      `json:"running"`
	Error         string    `json:"error,omitempty"`
	Warning       string    `json:"warning,omitempty"`
}

// DialFunc opens a TCP connection bound to iface.
type DialFunc func(ctx context.Context, iface, network, address string) (net.Conn, error)

// Runner executes one speedtest at a time.
type Runner struct {
	mu       sync.Mutex
	running  bool
	results  map[string]Result
	dial     DialFunc
	downURL  string
	upURL    string
	duration time.Duration
	maxBytes int64
}

func New(dial DialFunc) *Runner {
	if dial == nil {
		dial = DefaultDial
	}
	return &Runner{
		results:  map[string]Result{},
		dial:     dial,
		downURL:  DefaultDownURL,
		upURL:    DefaultUpURL,
		duration: DefaultDuration,
		maxBytes: MaxBytes,
	}
}

func (r *Runner) SetURLs(down, up string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if down != "" {
		r.downURL = down
	}
	if up != "" {
		r.upURL = up
	}
}

func (r *Runner) Latest() map[string]Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]Result, len(r.results))
	for k, v := range r.results {
		out[k] = v
	}
	return out
}

func (r *Runner) LatestFor(iface string) (Result, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	got, ok := r.results[iface]
	return got, ok
}

func (r *Runner) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

// Run starts a bounded download+upload test bound to iface.
func (r *Runner) Run(ctx context.Context, iface string, warning string) (Result, error) {
	if iface == "" {
		return Result{}, fmt.Errorf("interface is required")
	}
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return Result{}, fmt.Errorf("a speedtest is already running")
	}
	r.running = true
	start := time.Now().UTC()
	r.results[iface] = Result{Interface: iface, Running: true, StartedAt: start, Warning: warning}
	downURL, upURL := r.downURL, r.upURL
	duration, maxBytes := r.duration, r.maxBytes
	dial := r.dial
	r.mu.Unlock()

	defer func() {
		r.mu.Lock()
		r.running = false
		r.mu.Unlock()
	}()

	if duration <= 0 || duration > MaxDuration {
		duration = DefaultDuration
	}
	client := boundClient(dial, iface, duration+5*time.Second)

	res := Result{Interface: iface, StartedAt: start, Warning: warning}
	ping, err := measurePing(ctx, client, downURL)
	if err != nil {
		res.Error = err.Error()
		res.FinishedAt = time.Now().UTC()
		r.store(res)
		return res, err
	}
	res.PingMs = ping

	downBytes, downDur, err := download(ctx, client, downURL, duration, maxBytes)
	res.DownloadBytes = downBytes
	if downDur > 0 {
		res.DownloadMbps = mbps(downBytes, downDur)
	}
	if err != nil {
		res.Error = err.Error()
		res.FinishedAt = time.Now().UTC()
		res.DurationMs = time.Since(start).Milliseconds()
		r.store(res)
		return res, err
	}

	upBytes, upDur, err := upload(ctx, client, upURL, duration, maxBytes)
	res.UploadBytes = upBytes
	if upDur > 0 {
		res.UploadMbps = mbps(upBytes, upDur)
	}
	res.FinishedAt = time.Now().UTC()
	res.DurationMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		r.store(res)
		return res, err
	}
	r.store(res)
	return res, nil
}

func (r *Runner) store(res Result) {
	r.mu.Lock()
	r.results[res.Interface] = res
	r.mu.Unlock()
}

func boundClient(dial DialFunc, iface string, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				return dial(ctx, iface, network, address)
			},
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 8 * time.Second,
			DisableKeepAlives:     true,
		},
	}
}

func measurePing(ctx context.Context, client *http.Client, rawURL string) (float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, fmt.Errorf("speedtest ping HTTP %d", resp.StatusCode)
	}
	return float64(time.Since(start).Microseconds()) / 1000, nil
}

func download(ctx context.Context, client *http.Client, rawURL string, duration time.Duration, maxBytes int64) (int64, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, 0, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, time.Since(start), nil
		}
		return 0, 0, err
	}
	defer resp.Body.Close()
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, maxBytes))
	elapsed := time.Since(start)
	if err != nil && ctx.Err() == nil {
		return n, elapsed, err
	}
	return n, elapsed, nil
}

type limitedReader struct {
	mu        sync.Mutex
	remaining int64
	deadline  time.Time
}

func (l *limitedReader) Read(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Now().After(l.deadline) || l.remaining <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > l.remaining {
		p = p[:l.remaining]
	}
	for i := range p {
		p[i] = byte(i)
	}
	l.remaining -= int64(len(p))
	return len(p), nil
}

func (l *limitedReader) sent(maxBytes int64) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return maxBytes - l.remaining
}

func upload(ctx context.Context, client *http.Client, rawURL string, duration time.Duration, maxBytes int64) (int64, time.Duration, error) {
	body := &limitedReader{remaining: maxBytes, deadline: time.Now().Add(duration)}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, body)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	start := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(start)
	sent := body.sent(maxBytes)
	if err != nil {
		if ctx.Err() != nil || time.Now().After(body.deadline) {
			return sent, elapsed, nil
		}
		return sent, elapsed, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return sent, elapsed, nil
}

func mbps(bytes int64, d time.Duration) float64 {
	if d <= 0 {
		return 0
	}
	return (float64(bytes) * 8) / d.Seconds() / 1e6
}
