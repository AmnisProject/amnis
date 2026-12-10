// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import (
	"context"
	"math"
	"sync"
	"time"
)

// MetricPoint is a compact fixed-size time-series sample stored in the in-memory ring buffer.
type MetricPoint struct {
	TimestampUnix   int64   `json:"ts"`
	VPNRxBytes      uint64  `json:"vpn_rx_bytes"`
	VPNTxBytes      uint64  `json:"vpn_tx_bytes"`
	HandshakeAgeSec int64   `json:"handshake_age_sec"`
	DNSQPS          float64 `json:"dns_qps"`
	DNSAvgLatencyMs float64 `json:"dns_avg_latency_ms"`
	RSSKB           int     `json:"rss_kb"`
	GoHeapKB        int     `json:"go_heap_kb"`
	Goroutines      int     `json:"goroutines"`
	IPSetCount      int     `json:"ipset_count"`
	VPNActive       bool    `json:"vpn_active"`
}

// RingBuffer stores up to cap MetricPoint entries with zero allocations on Push.
type RingBuffer struct {
	mu    sync.RWMutex
	buf   []MetricPoint
	head  int
	count int
}

// NewRingBuffer allocates a fixed-capacity ring buffer.
func NewRingBuffer(capacity int) *RingBuffer {
	if capacity <= 0 {
		capacity = 120
	}
	return &RingBuffer{
		buf: make([]MetricPoint, capacity),
	}
}

// Push appends a sample, overwriting the oldest entry when full.
func (r *RingBuffer) Push(pt *MetricPoint) {
	if pt == nil {
		return
	}
	r.mu.Lock()
	r.buf[r.head] = *pt
	r.head = (r.head + 1) % len(r.buf)
	if r.count < len(r.buf) {
		r.count++
	}
	r.mu.Unlock()
}

// Snapshot returns all buffered points in chronological (oldest -> newest) order.
func (r *RingBuffer) Snapshot() []MetricPoint {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]MetricPoint, r.count)
	if r.count == 0 {
		return out
	}
	start := (r.head - r.count + len(r.buf)) % len(r.buf)
	for i := 0; i < r.count; i++ {
		out[i] = r.buf[(start+i)%len(r.buf)]
	}
	return out
}

// DNSStatsFunc supplies cumulative DNS bridge counters without coupling telemetry to dns.
type DNSStatsFunc func() (queries, hits, bypass, directDev uint64)

// DNSExtendedStatsFunc supplies full DNS latency and per-upstream stats.
type DNSExtendedStatsFunc func() DNSSnapshot

// DNSProvider publishes DNS query counters, average latency, upstream breakdown, and rolling QPS.
type DNSProvider struct {
	fn        DNSStatsFunc
	extFn     DNSExtendedStatsFunc
	mu        sync.Mutex
	prevTotal uint64
	prevAt    time.Time
}

// NewDNSProvider constructs a DNS telemetry provider backed by fn.
func NewDNSProvider(fn DNSStatsFunc) *DNSProvider {
	return &DNSProvider{fn: fn}
}

// WithExtendedStats attaches an extended DNS stats callback (latency + upstream breakdown).
func (p *DNSProvider) WithExtendedStats(fn DNSExtendedStatsFunc) *DNSProvider {
	p.extFn = fn
	return p
}

// ID returns the provider identifier.
func (p *DNSProvider) ID() string { return "dns" }

// Provide updates DNSSnapshot counters and computes rolling QPS since the previous tick.
func (p *DNSProvider) Provide(_ context.Context, s *Snapshot) {
	if p.extFn == nil && p.fn == nil {
		return
	}
	var snap DNSSnapshot
	if p.extFn != nil {
		snap = p.extFn()
	} else {
		snap.QueriesTotal, snap.HitsTotal, snap.BypassTotal, snap.DirectDevTotal = p.fn()
	}
	now := time.Now()

	p.mu.Lock()
	var qps float64
	if !p.prevAt.IsZero() && snap.QueriesTotal >= p.prevTotal {
		if dt := now.Sub(p.prevAt).Seconds(); dt > 0.1 {
			qps = math.Round((float64(snap.QueriesTotal-p.prevTotal)/dt)*10) / 10
		}
	}
	p.prevTotal = snap.QueriesTotal
	p.prevAt = now
	p.mu.Unlock()

	snap.QPS = qps
	s.DNS = snap
}
