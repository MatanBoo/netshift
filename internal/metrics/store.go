package metrics

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	MinuteWindow = 24 * time.Hour
	TenMinWindow = 7 * 24 * time.Hour
	minuteStep   = time.Minute
	tenMinStep   = 10 * time.Minute
	maxMinute    = 24 * 60
	maxTenMin    = 7 * 24 * 6
)

// Sample is one probe round recorded into the rolling history.
type Sample struct {
	Time      time.Time
	Interface string
	Success   bool
	Latency   time.Duration
}

// Point is one aggregated bucket for a single interface.
type Point struct {
	Time         time.Time `json:"time"`
	AvgLatencyMs float64   `json:"avg_latency_ms"`
	LossPct      float64   `json:"loss_pct"`
	Samples      int       `json:"samples"`
}

// Series is the timestamped history for one interface.
type Series struct {
	Name   string  `json:"name"`
	Role   string  `json:"role,omitempty"`
	Points []Point `json:"points"`
}

// Response is returned by GET /api/v1/metrics.
type Response struct {
	Range      string   `json:"range"`
	Interval   string   `json:"interval"`
	Interfaces []Series `json:"interfaces"`
}

type bucketAcc struct {
	start    time.Time
	success  int
	fail     int
	latSum   time.Duration
	latCount int
}

func (b *bucketAcc) add(s Sample) {
	if s.Success {
		b.success++
		if s.Latency > 0 {
			b.latSum += s.Latency
			b.latCount++
		}
		return
	}
	b.fail++
}

func (b *bucketAcc) point() Point {
	total := b.success + b.fail
	p := Point{Time: b.start.UTC(), Samples: total}
	if total > 0 {
		p.LossPct = float64(b.fail) * 100 / float64(total)
	}
	if b.latCount > 0 {
		p.AvgLatencyMs = float64(b.latSum) / float64(b.latCount) / float64(time.Millisecond)
	}
	return p
}

type ifaceSeries struct {
	minute []Point
	ten    []Point
	curMin *bucketAcc
	curTen *bucketAcc
}

type diskFile struct {
	Minute map[string][]Point `json:"minute"`
	TenMin map[string][]Point `json:"ten_min"`
}

// Store keeps compact 1-minute / 24h and 10-minute / 7d buckets.
type Store struct {
	mu     sync.Mutex
	path   string
	ifaces map[string]*ifaceSeries
	dirty  bool
}

func New(path string) *Store {
	return &Store{path: strings.TrimSpace(path), ifaces: map[string]*ifaceSeries{}}
}

func (s *Store) Load() error {
	if s.path == "" {
		return nil
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	var disk diskFile
	if err := json.Unmarshal(data, &disk); err != nil {
		return fmt.Errorf("parse metrics %s: %w", s.path, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	for name, points := range disk.Minute {
		ser := s.seriesLocked(name)
		ser.minute = trimPoints(points, now.Add(-MinuteWindow), maxMinute)
	}
	for name, points := range disk.TenMin {
		ser := s.seriesLocked(name)
		ser.ten = trimPoints(points, now.Add(-TenMinWindow), maxTenMin)
	}
	return nil
}

func (s *Store) Record(sample Sample) {
	name := strings.TrimSpace(sample.Interface)
	if name == "" {
		return
	}
	if sample.Time.IsZero() {
		sample.Time = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ser := s.seriesLocked(name)
	s.rollLocked(ser, sample.Time.UTC())
	ser.curMin.add(sample)
	ser.curTen.add(sample)
	s.dirty = true
}

func (s *Store) Query(rng string, roles map[string]string) (Response, error) {
	rng = strings.ToLower(strings.TrimSpace(rng))
	if rng == "" {
		rng = "24h"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	for _, ser := range s.ifaces {
		s.flushOpenLocked(ser, now)
	}
	out := Response{Range: rng}
	var cutoff time.Time
	switch rng {
	case "24h":
		out.Interval = "1m"
		cutoff = now.Add(-MinuteWindow)
	case "7d":
		out.Interval = "10m"
		cutoff = now.Add(-TenMinWindow)
	default:
		return Response{}, fmt.Errorf("range must be 24h or 7d")
	}
	names := make([]string, 0, len(s.ifaces))
	for name := range s.ifaces {
		names = append(names, name)
	}
	// Keep a stable primary-then-backup order when roles are known.
	sortNames(names, roles)
	for _, name := range names {
		ser := s.ifaces[name]
		src := ser.minute
		open := ser.curMin
		if rng == "7d" {
			src = ser.ten
			open = ser.curTen
		}
		points := append([]Point(nil), src...)
		if open != nil && open.success+open.fail > 0 {
			points = append(points, open.point())
		}
		points = trimPoints(points, cutoff, 0)
		role := ""
		if roles != nil {
			role = roles[name]
		}
		out.Interfaces = append(out.Interfaces, Series{Name: name, Role: role, Points: points})
	}
	if out.Interfaces == nil {
		out.Interfaces = []Series{}
	}
	return out, nil
}

func (s *Store) Flush() error {
	s.mu.Lock()
	if s.path == "" || !s.dirty {
		s.mu.Unlock()
		return nil
	}
	now := time.Now().UTC()
	for _, ser := range s.ifaces {
		s.flushOpenLocked(ser, now)
	}
	s.pruneLocked(now)
	path := s.path
	disk := s.diskLocked()
	s.dirty = false
	s.mu.Unlock()
	return writeAtomic(path, disk)
}

func (s *Store) seriesLocked(name string) *ifaceSeries {
	ser := s.ifaces[name]
	if ser == nil {
		ser = &ifaceSeries{}
		s.ifaces[name] = ser
	}
	return ser
}

func (s *Store) rollLocked(ser *ifaceSeries, now time.Time) {
	minStart := now.Truncate(minuteStep)
	tenStart := now.Truncate(tenMinStep)
	if ser.curMin == nil {
		ser.curMin = &bucketAcc{start: minStart}
	} else if !ser.curMin.start.Equal(minStart) {
		ser.minute = append(ser.minute, ser.curMin.point())
		ser.minute = trimPoints(ser.minute, now.Add(-MinuteWindow), maxMinute)
		ser.curMin = &bucketAcc{start: minStart}
	}
	if ser.curTen == nil {
		ser.curTen = &bucketAcc{start: tenStart}
	} else if !ser.curTen.start.Equal(tenStart) {
		ser.ten = append(ser.ten, ser.curTen.point())
		ser.ten = trimPoints(ser.ten, now.Add(-TenMinWindow), maxTenMin)
		ser.curTen = &bucketAcc{start: tenStart}
	}
}

func (s *Store) flushOpenLocked(ser *ifaceSeries, now time.Time) {
	s.rollLocked(ser, now)
}

func (s *Store) diskLocked() diskFile {
	disk := diskFile{Minute: map[string][]Point{}, TenMin: map[string][]Point{}}
	now := time.Now().UTC()
	for name, ser := range s.ifaces {
		minute := append([]Point(nil), ser.minute...)
		ten := append([]Point(nil), ser.ten...)
		if ser.curMin != nil && ser.curMin.success+ser.curMin.fail > 0 {
			minute = append(minute, ser.curMin.point())
		}
		if ser.curTen != nil && ser.curTen.success+ser.curTen.fail > 0 {
			ten = append(ten, ser.curTen.point())
		}
		disk.Minute[name] = trimPoints(minute, now.Add(-MinuteWindow), maxMinute)
		disk.TenMin[name] = trimPoints(ten, now.Add(-TenMinWindow), maxTenMin)
	}
	return disk
}

func (s *Store) pruneLocked(now time.Time) {
	cutoff := now.Add(-TenMinWindow)
	for name, ser := range s.ifaces {
		ser.minute = trimPoints(ser.minute, now.Add(-MinuteWindow), maxMinute)
		ser.ten = trimPoints(ser.ten, cutoff, maxTenMin)
		if len(ser.minute) == 0 && len(ser.ten) == 0 && (ser.curMin == nil || ser.curMin.success+ser.curMin.fail == 0) && (ser.curTen == nil || ser.curTen.success+ser.curTen.fail == 0) {
			delete(s.ifaces, name)
		}
	}
}

func trimPoints(in []Point, cutoff time.Time, max int) []Point {
	i := 0
	for i < len(in) && in[i].Time.Before(cutoff) {
		i++
	}
	out := in[i:]
	if max > 0 && len(out) > max {
		out = out[len(out)-max:]
	}
	if i == 0 && len(out) == len(in) {
		return in
	}
	cp := make([]Point, len(out))
	copy(cp, out)
	return cp
}

func sortNames(names []string, roles map[string]string) {
	sort.Slice(names, func(i, j int) bool {
		return lessName(names[i], names[j], roles)
	})
}

func lessName(a, b string, roles map[string]string) bool {
	ra, rb := roles[a], roles[b]
	if ra == "primary" && rb != "primary" {
		return true
	}
	if rb == "primary" && ra != "primary" {
		return false
	}
	if ra == "backup" && rb != "backup" && rb != "primary" {
		return true
	}
	if rb == "backup" && ra != "backup" && ra != "primary" {
		return false
	}
	return a < b
}

func writeAtomic(path string, disk diskFile) error {
	data, err := json.Marshal(disk)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".netshift-metrics-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}
