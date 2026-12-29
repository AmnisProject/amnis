// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"context"
	"log/slog"
	"math"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// QueryEvent captures a single DNS snooping decision for the Live DNS Inspector SSE feed.
type QueryEvent struct {
	Timestamp  time.Time `json:"ts"`
	TookUs     int64     `json:"took_us"`
	ClientIP   string    `json:"client_ip"`
	DeviceName string    `json:"device_name,omitempty"`
	Domain     string    `json:"domain"`
	Proto      string    `json:"proto"`
	Status     string    `json:"status"`
	RouteID    uint32    `json:"route_id"`
	ListName   string    `json:"list_name,omitempty"`
	Upstream   string    `json:"upstream,omitempty"`
	IPs        []string  `json:"ips,omitempty"`
}

// UpstreamStat summarizes query volume and average latency for a single DNS upstream target.
type UpstreamStat struct {
	Target       string  `json:"target"`
	Role         string  `json:"role"` // "primary" | "ndm_failover" | "fallback"
	Queries      uint64  `json:"queries"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
}

// ExtendedStats captures cumulative counters, average latency, AAAA blocks, and per-upstream breakdown.
type ExtendedStats struct {
	Queries      uint64
	Hits         uint64
	Bypass       uint64
	DirectDev    uint64
	BlockedAAAA  uint64
	AvgLatencyMs float64
	Upstreams    []UpstreamStat
	TopClients   []ClientStat
}

// EventSink receives non-blocking DNS query events when the WebUI Inspector is active.
type EventSink func(*QueryEvent)

// dnsCounters holds 64-bit atomic counters strictly at the top of the struct (MIPS32 8-byte aligned).
type dnsCounters struct {
	queriesTotal     atomic.Uint64
	hitsTotal        atomic.Uint64
	bypassTotal      atomic.Uint64
	directDevTotal   atomic.Uint64
	latencySumUs     atomic.Uint64
	latencyCount     atomic.Uint64
	blockedAAAATotal atomic.Uint64
	primaryUpTotal   atomic.Uint64
	primaryUpSumUs   atomic.Uint64
	ndmFailoverTotal atomic.Uint64
	ndmFailoverSumUs atomic.Uint64
	fallbackTotal    atomic.Uint64
	fallbackSumUs    atomic.Uint64
	sink             atomic.Pointer[EventSink]
}

// SetEventSink attaches (or clears when nil) the live DNS event sink.
// When nil, zero event allocations occur on the DNS hot path.
func (b *AmnisDNSBridge) SetEventSink(fn EventSink) {
	if b.stats == nil {
		return
	}
	if fn == nil {
		b.stats.sink.Store(nil)
		return
	}
	b.stats.sink.Store(&fn)
}

// Stats returns cumulative DNS micro-proxy counters lock-free.
func (b *AmnisDNSBridge) Stats() (queries, hits, bypass, directDev uint64) {
	if b.stats == nil {
		return 0, 0, 0, 0
	}
	return b.stats.queriesTotal.Load(),
		b.stats.hitsTotal.Load(),
		b.stats.bypassTotal.Load(),
		b.stats.directDevTotal.Load()
}

// ExtendedStats returns latency and per-upstream breakdown counters lock-free.
func (b *AmnisDNSBridge) ExtendedStats() ExtendedStats {
	if b.stats == nil {
		return ExtendedStats{}
	}
	b.mu.RLock()
	primaryAddr := b.upstreamAddr
	builtInDoH := b.builtInDoH
	b.mu.RUnlock()
	if primaryAddr == "" {
		primaryAddr = defaultLocalUpstream
	}
	primaryTarget := primaryAddr
	primaryRole := "primary"
	if builtInDoH && primaryAddr == defaultLocalUpstream {
		primaryTarget = "builtin-doh"
		primaryRole = "doh"
	}

	q := b.stats.queriesTotal.Load()
	latCnt := b.stats.latencyCount.Load()
	latSum := b.stats.latencySumUs.Load()
	avgMs := avgUsToMs(latSum, latCnt)

	upstreams := make([]UpstreamStat, 0, 3)
	pCnt := b.stats.primaryUpTotal.Load()
	upstreams = append(upstreams, UpstreamStat{
		Target:       primaryTarget,
		Role:         primaryRole,
		Queries:      pCnt,
		AvgLatencyMs: avgUsToMs(b.stats.primaryUpSumUs.Load(), pCnt),
	})
	if nCnt := b.stats.ndmFailoverTotal.Load(); nCnt > 0 {
		upstreams = append(upstreams, UpstreamStat{
			Target:       defaultLocalUpstream,
			Role:         "ndm_failover",
			Queries:      nCnt,
			AvgLatencyMs: avgUsToMs(b.stats.ndmFailoverSumUs.Load(), nCnt),
		})
	}
	if fCnt := b.stats.fallbackTotal.Load(); fCnt > 0 {
		upstreams = append(upstreams, UpstreamStat{
			Target:       plaintextFallback,
			Role:         "fallback",
			Queries:      fCnt,
			AvgLatencyMs: avgUsToMs(b.stats.fallbackSumUs.Load(), fCnt),
		})
	}

	return ExtendedStats{
		Queries:      q,
		Hits:         b.stats.hitsTotal.Load(),
		Bypass:       b.stats.bypassTotal.Load(),
		DirectDev:    b.stats.directDevTotal.Load(),
		BlockedAAAA:  b.stats.blockedAAAATotal.Load(),
		AvgLatencyMs: avgMs,
		Upstreams:    upstreams,
		TopClients:   b.TopClients24h(defaultTopClientsLimit),
	}
}

func avgUsToMs(sumUs, count uint64) float64 {
	if count == 0 {
		return 0
	}
	return math.Round((float64(sumUs)/float64(count))/100.0) / 10.0
}

func (b *AmnisDNSBridge) recordBlockedAAAA() {
	if b.stats != nil {
		b.stats.blockedAAAATotal.Add(1)
	}
}

func (b *AmnisDNSBridge) recordQueryEvent(
	proto, clientIP, deviceName, domain, status string, routeID uint32,
	listName, upstreamUsed, primaryAddr string, ips []string, took time.Duration,
) {
	if b.stats == nil {
		return
	}
	tookUs := uint64(max(0, took.Microseconds()))
	b.stats.queriesTotal.Add(1)
	b.stats.latencySumUs.Add(tookUs)
	b.stats.latencyCount.Add(1)
	switch {
	case upstreamUsed == plaintextFallback && primaryAddr != plaintextFallback:
		b.stats.fallbackTotal.Add(1)
		b.stats.fallbackSumUs.Add(tookUs)
	case upstreamUsed == defaultLocalUpstream && primaryAddr != defaultLocalUpstream:
		b.stats.ndmFailoverTotal.Add(1)
		b.stats.ndmFailoverSumUs.Add(tookUs)
	default:
		b.stats.primaryUpTotal.Add(1)
		b.stats.primaryUpSumUs.Add(tookUs)
	}
	switch status {
	case "HIT":
		b.stats.hitsTotal.Add(1)
	case "BYPASS":
		b.stats.bypassTotal.Add(1)
	case "DIRECT_DEV":
		b.stats.directDevTotal.Add(1)
	}
	now := time.Now()
	b.clientStats.Record(now, clientIP, deviceName, status)
	sinkPtr := b.stats.sink.Load()
	if sinkPtr == nil || *sinkPtr == nil {
		return
	}
	(*sinkPtr)(&QueryEvent{
		Timestamp: now, TookUs: took.Microseconds(), ClientIP: clientIP, DeviceName: deviceName,
		Domain: domain, Proto: proto, Status: status, RouteID: routeID,
		ListName: listName, Upstream: upstreamUsed, IPs: ips,
	})
}

func (b *AmnisDNSBridge) logProcessedQuery(
	op, clientIP, devName, domain, status string, routeID uint32,
	listName, upstreamUsed string, ips []string, took time.Duration,
) {
	attrs := make([]slog.Attr, 0, 10)
	attrs = append(attrs,
		slog.String(logger.KeyOp, op), slog.String(logger.KeyClient, clientIP),
		slog.String(logger.KeyDomain, domain), slog.String(logger.KeyStatus, status),
		slog.Duration(logger.KeyTook, took),
	)
	if devName != "" {
		attrs = append(attrs, slog.String(logger.KeyDevice, devName))
	}
	if listName != "" {
		attrs = append(attrs, slog.String(logger.KeyList, listName))
	}
	if routeID > 1 {
		attrs = append(attrs, slog.Uint64(logger.KeyRouteID, uint64(routeID)))
	}
	if upstreamUsed != "" {
		attrs = append(attrs, slog.String(logger.KeyUpstream, upstreamUsed))
	}
	if len(ips) > 0 {
		attrs = append(attrs, slog.String(logger.KeyIPs, strings.Join(ips[:min(len(ips), 4)], ",")))
	}
	b.qlog.LogAttrs(context.Background(), slog.LevelInfo, "dns query processed", attrs...)
}
