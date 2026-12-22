package health

import (
	"sync"
	"time"
)

// DefaultRingSize is the number of recent probe rounds kept for charts.
const DefaultRingSize = 60

// Point is one stored probe round for sparkline charts and the Web UI.
type Point struct {
	Time    time.Time     `json:"time"`
	Success bool          `json:"success"`
	Latency time.Duration `json:"-"`
}

// PointJSON is the API encoding of a probe sample.
type PointJSON struct {
	Time      time.Time `json:"time"`
	Success   bool      `json:"success"`
	LatencyMs float64   `json:"latency_ms"`
}

// Ring is a concurrency-safe fixed-size buffer of recent probe samples.
type Ring struct {
	mu     sync.Mutex
	size   int
	points []Point
}

func NewRing(size int) *Ring {
	if size < 1 {
		size = DefaultRingSize
	}
	return &Ring{size: size, points: make([]Point, 0, size)}
}

func (r *Ring) Size() int {
	if r == nil {
		return 0
	}
	return r.size
}

func (r *Ring) Add(p Point) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.points = append(r.points, p)
	if len(r.points) > r.size {
		r.points = append([]Point(nil), r.points[len(r.points)-r.size:]...)
	}
}

// Snapshot returns a copy of samples from oldest to newest.
func (r *Ring) Snapshot() []Point {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Point, len(r.points))
	copy(out, r.points)
	return out
}

func (r *Ring) Last() (Point, bool) {
	if r == nil {
		return Point{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.points) == 0 {
		return Point{}, false
	}
	return r.points[len(r.points)-1], true
}

func (r *Ring) Len() int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.points)
}

// JSONPoints converts stored samples into API-friendly values.
func JSONPoints(points []Point) []PointJSON {
	out := make([]PointJSON, len(points))
	for i, p := range points {
		ms := 0.0
		if p.Success {
			ms = float64(p.Latency) / float64(time.Millisecond)
		}
		out[i] = PointJSON{Time: p.Time.UTC(), Success: p.Success, LatencyMs: ms}
	}
	return out
}
