// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// Hub aggregates telemetry snapshots sequentially and serves lock-free reads.
type Hub struct {
	mu        sync.RWMutex
	log       *logger.Logger
	providers []Provider
	latest    atomic.Value // *Snapshot
	history   *RingBuffer
}

// NewHub initializes the telemetry aggregator with an empty initial snapshot.
func NewHub(l *logger.Logger) *Hub {
	h := &Hub{
		log: l.WithComponent("telemetry-hub"),
	}
	h.latest.Store(&Snapshot{
		Timestamp: time.Now(),
		Services: ServiceSnapshot{
			Workers: make(map[string]ServiceStatus),
		},
	})
	return h
}

// Register adds a telemetry provider to the aggregation cycle.
func (h *Hub) Register(p Provider) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.providers = append(h.providers, p)
	h.log.Info("registered telemetry provider",
		slog.String(logger.KeyOp, logger.OpBootstrap),
		slog.String("provider_id", p.ID()))
}

// Refresh executes all registered providers sequentially and publishes a new Snapshot.
func (h *Hub) Refresh(ctx context.Context) {
	start := time.Now()

	h.mu.RLock()
	providers := make([]Provider, len(h.providers))
	copy(providers, h.providers)
	h.mu.RUnlock()

	snap := &Snapshot{
		Timestamp: start,
		Services: ServiceSnapshot{
			Workers: make(map[string]ServiceStatus),
		},
	}

	for _, p := range providers {
		if ctx.Err() != nil {
			return
		}
		h.provideSafely(ctx, p, snap)
	}

	if ctx.Err() != nil {
		return
	}
	h.latest.Store(snap)

	h.mu.RLock()
	hist := h.history
	h.mu.RUnlock()
	if hist != nil {
		hist.Push(&MetricPoint{
			TimestampUnix:   snap.Timestamp.Unix(),
			VPNRxBytes:      snap.Network.VPNRxBytes,
			VPNTxBytes:      snap.Network.VPNTxBytes,
			HandshakeAgeSec: int64(snap.Network.VPNHandshakeAge.Seconds()),
			DNSQPS:          snap.DNS.QPS,
			DNSAvgLatencyMs: snap.DNS.AvgLatencyMs,
			RSSKB:           snap.System.ProcRSSKB,
			GoHeapKB:        snap.System.GoHeapKB,
			Goroutines:      snap.System.Goroutines,
			IPSetCount:      snap.Intelligence.IPSetCount,
			VPNActive:       snap.Network.VPNActive,
		})
	}

	h.log.Debug("telemetry refresh cycle complete",
		slog.String(logger.KeyOp, logger.OpMonitor),
		slog.Duration(logger.KeyTook, time.Since(start)))
}

// EnableHistory allocates the fixed-size metrics ring buffer (only enabled when WebUI is active).
func (h *Hub) EnableHistory(capacity int) {
	h.mu.Lock()
	if h.history == nil {
		h.history = NewRingBuffer(capacity)
	}
	h.mu.Unlock()
}

// History returns buffered MetricPoints in chronological order (empty when history is disabled).
func (h *Hub) History() []MetricPoint {
	h.mu.RLock()
	hist := h.history
	h.mu.RUnlock()
	if hist == nil {
		return []MetricPoint{}
	}
	return hist.Snapshot()
}

// Latest returns the most recent published Snapshot without locking.
func (h *Hub) Latest() *Snapshot {
	return h.latest.Load().(*Snapshot)
}

// TickLoop drives periodic telemetry refreshes and resource heartbeats until ctx is cancelled.
func (h *Hub) TickLoop(ctx context.Context, interval time.Duration) {
	h.log.Info("telemetry tick loop starting",
		slog.String(logger.KeyOp, logger.OpMonitor),
		slog.Duration("interval", interval))

	h.Refresh(ctx)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			h.log.Info("telemetry tick loop stopping",
				slog.String(logger.KeyOp, logger.OpMonitor))
			return
		case <-ticker.C:
			h.Refresh(ctx)
			h.LogHeartbeat()
		}
	}
}

// LogHeartbeat writes a structured resource consumption summary to the system log.
func (h *Hub) LogHeartbeat() {
	snap := h.Latest()
	if snap == nil {
		return
	}
	var load1m float64
	if len(snap.System.LoadAverage) > 0 {
		load1m = snap.System.LoadAverage[0]
	}
	h.log.Info("resource-heartbeat",
		slog.String(logger.KeyOp, "resource-heartbeat"),
		slog.String("uptime", snap.System.Uptime.Round(time.Second).String()),
		slog.Int("rss_kb", snap.System.ProcRSSKB),
		slog.Int("go_heap_kb", snap.System.GoHeapKB),
		slog.Int("go_sys_kb", snap.System.GoSysKB),
		slog.Int("goroutines", snap.System.Goroutines),
		slog.Float64("load_1m", load1m),
		slog.Int("mem_used_mb", snap.System.MemoryUsedMB),
		slog.Int("mem_free_mb", snap.System.MemoryFreeMB),
		slog.Int("ipset_count", snap.Intelligence.IPSetCount),
		slog.Bool("vpn_active", snap.Network.VPNActive))
}

func (h *Hub) provideSafely(ctx context.Context, p Provider, s *Snapshot) {
	defer func() {
		if r := recover(); r != nil {
			h.log.Error("telemetry provider panic",
				slog.String("provider_id", p.ID()),
				slog.Any("recover", r))
		}
	}()
	p.Provide(ctx, s)
}
