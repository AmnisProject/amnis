// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	clientStatsHours         = 24
	maxTrackedClientsPerHour = 128
	defaultTopClientsLimit   = 8
)

// ClientStat summarizes 24-hour rolling DNS query volume for a single LAN client.
type ClientStat struct {
	ClientIP   string `json:"client_ip"`
	DeviceName string `json:"device_name,omitempty"`
	Queries    uint64 `json:"queries"`
	Hits       uint64 `json:"hits"`
}

type clientHourEntry struct {
	name    string
	queries uint64
	hits    uint64
}

type clientHourBucket struct {
	hourUnix int64
	clients  map[string]*clientHourEntry
}

// clientStatsTracker maintains bounded per-client DNS counters across a 24-hour rolling window.
type clientStatsTracker struct {
	mu      sync.Mutex
	buckets [clientStatsHours]clientHourBucket
}

func newClientStatsTracker() *clientStatsTracker {
	return &clientStatsTracker{}
}

func hourSlot(hourUnix int64) int {
	h := hourUnix / 3600
	s := int(h % clientStatsHours)
	if s < 0 {
		s += clientStatsHours
	}
	return s
}

// Record increments the hourly bucket counter for clientIP.
func (t *clientStatsTracker) Record(ts time.Time, clientIP, deviceName, status string) {
	if t == nil {
		return
	}
	ip := strings.TrimSpace(clientIP)
	if ip == "" {
		return
	}
	if ts.IsZero() {
		ts = time.Now()
	}
	hourUnix := ts.UTC().Truncate(time.Hour).Unix()
	slot := hourSlot(hourUnix)
	name := strings.TrimSpace(deviceName)
	isHit := status == "HIT"

	t.mu.Lock()
	defer t.mu.Unlock()

	b := &t.buckets[slot]
	if b.hourUnix != hourUnix {
		if hourUnix < b.hourUnix {
			return
		}
		b.hourUnix = hourUnix
		b.clients = make(map[string]*clientHourEntry)
	}
	if b.clients == nil {
		b.clients = make(map[string]*clientHourEntry)
	}
	entry, ok := b.clients[ip]
	if !ok {
		if len(b.clients) >= maxTrackedClientsPerHour {
			return
		}
		entry = &clientHourEntry{}
		b.clients[ip] = entry
	}
	entry.queries++
	if isHit {
		entry.hits++
	}
	if name != "" {
		entry.name = name
	}
}

// Hydrate replays historical query events from the last 24 hours into the tracker.
func (t *clientStatsTracker) Hydrate(events []QueryEvent, now time.Time) {
	if t == nil || len(events) == 0 {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	cutoff := now.UTC().Truncate(time.Hour).Add(-(clientStatsHours - 1) * time.Hour)
	for i := range events {
		ev := &events[i]
		if ev.Timestamp.IsZero() || ev.Timestamp.Before(cutoff) {
			continue
		}
		t.Record(ev.Timestamp, ev.ClientIP, ev.DeviceName, ev.Status)
	}
}

// Top24h returns the top limit clients by query count across the rolling 24-hour window.
func (t *clientStatsTracker) Top24h(now time.Time, limit int) []ClientStat {
	if t == nil || limit <= 0 {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	nowHour := now.UTC().Truncate(time.Hour).Unix()
	cutoff := nowHour - int64(clientStatsHours-1)*3600

	type agg struct {
		name     string
		nameHour int64
		queries  uint64
		hits     uint64
		clientIP string
	}

	t.mu.Lock()
	totals := make(map[string]*agg)
	for i := range t.buckets {
		b := &t.buckets[i]
		if b.hourUnix < cutoff || b.hourUnix > nowHour || len(b.clients) == 0 {
			continue
		}
		for ip, e := range b.clients {
			a, ok := totals[ip]
			if !ok {
				a = &agg{clientIP: ip}
				totals[ip] = a
			}
			a.queries += e.queries
			a.hits += e.hits
			if e.name != "" && b.hourUnix >= a.nameHour {
				a.name = e.name
				a.nameHour = b.hourUnix
			}
		}
	}
	t.mu.Unlock()

	if len(totals) == 0 {
		return nil
	}
	out := make([]ClientStat, 0, len(totals))
	for _, a := range totals {
		out = append(out, ClientStat{
			ClientIP:   a.clientIP,
			DeviceName: a.name,
			Queries:    a.queries,
			Hits:       a.hits,
		})
	}
	slices.SortFunc(out, func(a, b ClientStat) int {
		if c := cmp.Compare(b.Queries, a.Queries); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Hits, a.Hits); c != 0 {
			return c
		}
		return cmp.Compare(a.ClientIP, b.ClientIP)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// HydrateClientStats seeds the 24-hour DNS client tracker from persisted query log events.
func (b *AmnisDNSBridge) HydrateClientStats(events []QueryEvent) {
	if b == nil || b.clientStats == nil {
		return
	}
	b.clientStats.Hydrate(events, time.Now())
}

// TopClients24h returns the top DNS clients observed over the last 24 hours.
func (b *AmnisDNSBridge) TopClients24h(limit int) []ClientStat {
	if b == nil || b.clientStats == nil {
		return nil
	}
	return b.clientStats.Top24h(time.Now(), limit)
}
