package web

import (
	"net/http"
	"sync"
)

// liveBus wakes SSE subscribers as soon as a successful mutation lands so the
// Web UI and native clients refresh without waiting for the next 1s tick.
type liveBus struct {
	mu   sync.Mutex
	gen  uint64
	wait chan struct{}
}

func newLiveBus() *liveBus {
	return &liveBus{wait: make(chan struct{})}
}

func (b *liveBus) notify() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.gen++
	close(b.wait)
	b.wait = make(chan struct{})
	b.mu.Unlock()
}

func (b *liveBus) snapshot() (uint64, <-chan struct{}) {
	if b == nil {
		return 0, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.gen, b.wait
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func notifyMutations(bus *liveBus, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		if rec.code >= 200 && rec.code < 300 {
			bus.notify()
		}
	})
}
