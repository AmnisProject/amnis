// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package devices

import "time"

const (
	conntrackWindowHours  = 24
	maxTrackedDevsPerHour = 256
)

type conntrackHourBucket struct {
	hourUnix int64
	devs     map[string]TrafficStats
}

// conntrackTrafficWindow accumulates per-device VPN RX/TX byte deltas over a rolling 24-hour window.
// Caller must hold synchronization around Add and Totals24h.
type conntrackTrafficWindow struct {
	buckets [conntrackWindowHours]conntrackHourBucket
}

func ctHourSlot(hourUnix int64) int {
	s := int((hourUnix / 3600) % conntrackWindowHours)
	if s < 0 {
		s += conntrackWindowHours
	}
	return s
}

// Add folds rx/tx byte deltas for devKey into the hourly bucket containing now.
func (w *conntrackTrafficWindow) Add(now time.Time, devKey string, rx, tx uint64) {
	if devKey == "" || (rx == 0 && tx == 0) {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	hourUnix := now.UTC().Truncate(time.Hour).Unix()
	b := &w.buckets[ctHourSlot(hourUnix)]
	if b.hourUnix != hourUnix {
		if hourUnix < b.hourUnix {
			return
		}
		b.hourUnix = hourUnix
		b.devs = make(map[string]TrafficStats)
	}
	if b.devs == nil {
		b.devs = make(map[string]TrafficStats)
	}
	st, exists := b.devs[devKey]
	if !exists && len(b.devs) >= maxTrackedDevsPerHour {
		return
	}
	st.VPNRxBytes += rx
	st.VPNTxBytes += tx
	b.devs[devKey] = st
}

// Totals24h returns aggregated per-device VPN traffic over the rolling 24-hour window ending at now.
func (w *conntrackTrafficWindow) Totals24h(now time.Time) map[string]TrafficStats {
	if now.IsZero() {
		now = time.Now()
	}
	nowHour := now.UTC().Truncate(time.Hour).Unix()
	cutoff := nowHour - int64(conntrackWindowHours-1)*3600

	out := make(map[string]TrafficStats)
	for i := range w.buckets {
		b := &w.buckets[i]
		if b.hourUnix < cutoff || b.hourUnix > nowHour || len(b.devs) == 0 {
			continue
		}
		for devKey, st := range b.devs {
			cur := out[devKey]
			cur.VPNRxBytes += st.VPNRxBytes
			cur.VPNTxBytes += st.VPNTxBytes
			out[devKey] = cur
		}
	}
	return out
}
