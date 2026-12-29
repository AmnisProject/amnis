// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package devices

import (
	"testing"
	"time"
)

func TestConntrackTrafficWindow_Rolling24h(t *testing.T) {
	t.Parallel()
	var w conntrackTrafficWindow
	t0 := time.Date(2026, 12, 30, 8, 20, 0, 0, time.UTC)

	w.Add(t0, "aa:bb:cc:dd:ee:01", 1000, 200)
	w.Add(t0.Add(2*time.Hour), "aa:bb:cc:dd:ee:01", 500, 100)
	w.Add(t0.Add(2*time.Hour), "aa:bb:cc:dd:ee:02", 300, 50)

	got := w.Totals24h(t0.Add(3 * time.Hour))
	if got["aa:bb:cc:dd:ee:01"].VPNRxBytes != 1500 || got["aa:bb:cc:dd:ee:01"].VPNTxBytes != 300 {
		t.Fatalf("mac01 totals = %+v, want rx=1500 tx=300", got["aa:bb:cc:dd:ee:01"])
	}
	if got["aa:bb:cc:dd:ee:02"].VPNRxBytes != 300 {
		t.Fatalf("mac02 totals = %+v, want rx=300", got["aa:bb:cc:dd:ee:02"])
	}

	// 24 hours after t0: hour 8 bucket expires, hour 10 bucket remains.
	afterExpiry := w.Totals24h(t0.Add(24 * time.Hour))
	if afterExpiry["aa:bb:cc:dd:ee:01"].VPNRxBytes != 500 || afterExpiry["aa:bb:cc:dd:ee:01"].VPNTxBytes != 100 {
		t.Fatalf("mac01 after 24h expiry = %+v, want rx=500 tx=100", afterExpiry["aa:bb:cc:dd:ee:01"])
	}
}
