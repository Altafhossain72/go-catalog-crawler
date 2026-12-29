package pipeline

import (
	"fmt"
	"net/http"
	"runtime"
	rtmetrics "runtime/metrics"
	"sync"
	"sync/atomic"
	"time"
)

// Metrics records lock-free atomic operational counters suitable for Prometheus scraping
// and post-crawl audit summaries. Uses runtime/metrics (non-STW) instead of ReadMemStats.
type Metrics struct {
	startedAt time.Time

	Discovered      atomic.Int64
	Deduplicated    atomic.Int64
	Completed       atomic.Int64
	FailedRetryable atomic.Int64
	FailedPermanent atomic.Int64
	ManualReview    atomic.Int64
	HTTPRequests    atomic.Int64
	HTTPRetries     atomic.Int64
	CircuitTrips    atomic.Int64
	RateLimited     atomic.Int64
	WAFBlocked      atomic.Int64
	BytesReceived   atomic.Int64
	SkippedLines    atomic.Int64

	mu             sync.Mutex
	latencySumMs   float64
	latencyCount   int64
	latencyMaxMs   float64
	sizeChartFound atomic.Int64
	garmentFound   atomic.Int64
	reviewsFound   atomic.Int64
	ctlFound       atomic.Int64
}

// NewMetrics initializes crawl telemetry.
func NewMetrics() *Metrics {
	return &Metrics{startedAt: time.Now()}
}

// RecordLatency captures request/product processing duration.
func (m *Metrics) RecordLatency(d time.Duration) {
	ms := float64(d.Microseconds()) / 1000.0
	m.mu.Lock()
	m.latencySumMs += ms
	m.latencyCount++
	if ms > m.latencyMaxMs {
		m.latencyMaxMs = ms
	}
	m.mu.Unlock()
}

func readRuntimeMemory() (heapAllocBytes, heapObjects, gcCycles uint64) {
	samples := []rtmetrics.Sample{
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/gc/heap/objects:objects"},
		{Name: "/gc/cycles/total:gc-cycles"},
	}
	rtmetrics.Read(samples)
	if samples[0].Value.Kind() == rtmetrics.KindUint64 {
		heapAllocBytes = samples[0].Value.Uint64()
	}
	if samples[1].Value.Kind() == rtmetrics.KindUint64 {
		heapObjects = samples[1].Value.Uint64()
	}
	if samples[2].Value.Kind() == rtmetrics.KindUint64 {
		gcCycles = samples[2].Value.Uint64()
	}
	return heapAllocBytes, heapObjects, gcCycles
}

// Snapshot returns a point-in-time summary including non-STW runtime memory & goroutine hygiene.
func (m *Metrics) Snapshot() map[string]any {
	heapBytes, heapObjs, gcCycles := readRuntimeMemory()

	m.mu.Lock()
	avg := 0.0
	if m.latencyCount > 0 {
		avg = m.latencySumMs / float64(m.latencyCount)
	}
	maxLat := m.latencyMaxMs
	m.mu.Unlock()

	return map[string]any{
		"uptime_seconds":     time.Since(m.startedAt).Seconds(),
		"discovered":         m.Discovered.Load(),
		"deduplicated":       m.Deduplicated.Load(),
		"completed":          m.Completed.Load(),
		"failed_retryable":   m.FailedRetryable.Load(),
		"failed_permanent":   m.FailedPermanent.Load(),
		"manual_review":      m.ManualReview.Load(),
		"http_requests":      m.HTTPRequests.Load(),
		"http_retries":       m.HTTPRetries.Load(),
		"circuit_trips":      m.CircuitTrips.Load(),
		"rate_limited":       m.RateLimited.Load(),
		"waf_blocked":        m.WAFBlocked.Load(),
		"bytes_received":     m.BytesReceived.Load(),
		"skipped_lines":      m.SkippedLines.Load(),
		"size_chart_found":   m.sizeChartFound.Load(),
		"garment_meas_found": m.garmentFound.Load(),
		"reviews_found":      m.reviewsFound.Load(),
		"ctl_found":          m.ctlFound.Load(),
		"avg_latency_ms":     avg,
		"max_latency_ms":     maxLat,
		"heap_alloc_mib":     float64(heapBytes) / (1024 * 1024),
		"heap_objects":       heapObjs,
		"goroutines":         runtime.NumGoroutine(),
		"num_gc":             gcCycles,
	}
}

// Handler returns an http.Handler serving /healthz and Prometheus-format /metrics.
func (m *Metrics) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"status":"ok"}`)
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		heapBytes, _, gcCycles := readRuntimeMemory()
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = fmt.Fprintf(w, "crawler_products_discovered_total %d\n", m.Discovered.Load())
		_, _ = fmt.Fprintf(w, "crawler_products_deduplicated_total %d\n", m.Deduplicated.Load())
		_, _ = fmt.Fprintf(w, "crawler_products_completed_total %d\n", m.Completed.Load())
		_, _ = fmt.Fprintf(w, "crawler_products_failed_retryable_total %d\n", m.FailedRetryable.Load())
		_, _ = fmt.Fprintf(w, "crawler_products_failed_permanent_total %d\n", m.FailedPermanent.Load())
		_, _ = fmt.Fprintf(w, "crawler_products_manual_review_total %d\n", m.ManualReview.Load())
		_, _ = fmt.Fprintf(w, "crawler_skipped_lines_total %d\n", m.SkippedLines.Load())
		_, _ = fmt.Fprintf(w, "crawler_http_requests_total %d\n", m.HTTPRequests.Load())
		_, _ = fmt.Fprintf(w, "crawler_http_retries_total %d\n", m.HTTPRetries.Load())
		_, _ = fmt.Fprintf(w, "crawler_circuit_trips_total %d\n", m.CircuitTrips.Load())
		_, _ = fmt.Fprintf(w, "crawler_rate_limited_total %d\n", m.RateLimited.Load())
		_, _ = fmt.Fprintf(w, "crawler_waf_blocked_total %d\n", m.WAFBlocked.Load())
		_, _ = fmt.Fprintf(w, "crawler_bytes_received_total %d\n", m.BytesReceived.Load())
		_, _ = fmt.Fprintf(w, "crawler_heap_alloc_bytes %d\n", heapBytes)
		_, _ = fmt.Fprintf(w, "crawler_gc_cycles_total %d\n", gcCycles)
		_, _ = fmt.Fprintf(w, "crawler_goroutines %d\n", runtime.NumGoroutine())
	})
	return mux
}
