// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import "time"

const vpnWindowHours = 24

type vpnTrafficBucket struct {
	hourUnix int64
	rx       uint64
	tx       uint64
}

// vpnTrafficWindow tracks rolling 24-hour VPN RX/TX byte deltas in a fixed-size hourly ring.
// Caller must hold synchronization around Observe and Sum24h.
type vpnTrafficWindow struct {
	initialized bool
	prevIface   string
	prevRx      uint64
	prevTx      uint64
	buckets     [vpnWindowHours]vpnTrafficBucket
}

func vpnHourSlot(hourUnix int64) int {
	s := int((hourUnix / 3600) % vpnWindowHours)
	if s < 0 {
		s += vpnWindowHours
	}
	return s
}

// Observe folds interface counter deltas since the previous observation into the current hour bucket.
func (w *vpnTrafficWindow) Observe(now time.Time, iface string, rx, tx uint64) {
	if !w.initialized || iface != w.prevIface {
		w.initialized = true
		w.prevIface = iface
		w.prevRx = rx
		w.prevTx = tx
		return
	}

	var dRx, dTx uint64
	if rx >= w.prevRx {
		dRx = rx - w.prevRx
	} else {
		dRx = rx
	}
	if tx >= w.prevTx {
		dTx = tx - w.prevTx
	} else {
		dTx = tx
	}
	w.prevRx = rx
	w.prevTx = tx

	if dRx == 0 && dTx == 0 {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	hourUnix := now.UTC().Truncate(time.Hour).Unix()
	b := &w.buckets[vpnHourSlot(hourUnix)]
	if b.hourUnix != hourUnix {
		if hourUnix < b.hourUnix {
			return
		}
		b.hourUnix = hourUnix
		b.rx = 0
		b.tx = 0
	}
	b.rx += dRx
	b.tx += dTx
}

// Sum24h returns the rolling 24-hour RX and TX byte totals ending at now.
func (w *vpnTrafficWindow) Sum24h(now time.Time) (rx, tx uint64) {
	if now.IsZero() {
		now = time.Now()
	}
	nowHour := now.UTC().Truncate(time.Hour).Unix()
	cutoff := nowHour - int64(vpnWindowHours-1)*3600
	for i := range w.buckets {
		b := &w.buckets[i]
		if b.hourUnix < cutoff || b.hourUnix > nowHour {
			continue
		}
		rx += b.rx
		tx += b.tx
	}
	return rx, tx
}
