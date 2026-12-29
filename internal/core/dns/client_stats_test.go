// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"fmt"
	"testing"
	"time"
)

func TestClientStatsTracker_Rolling24hAndSorting(t *testing.T) {
	t.Parallel()

	tr := newClientStatsTracker()
	now := time.Date(2026, 12, 30, 14, 30, 0, 0, time.UTC)

	// Older than 24h window -> must be excluded from Top24h.
	tr.Record(now.Add(-25*time.Hour), "10.0.0.99", "stale-box", "HIT")

	// Inside 24h window.
	tr.Record(now.Add(-20*time.Hour), "10.0.0.10", "laptop-old", "PASS")
	tr.Record(now.Add(-2*time.Hour), "10.0.0.10", "laptop", "HIT")
	tr.Record(now.Add(-1*time.Hour), "10.0.0.10", "laptop", "HIT")

	tr.Record(now.Add(-3*time.Hour), "10.0.0.20", "phone", "PASS")
	tr.Record(now.Add(-10*time.Minute), "10.0.0.20", "phone", "PASS")

	tr.Record(now.Add(-5*time.Minute), "10.0.0.30", "tv", "HIT")

	top := tr.Top24h(now, 2)
	if len(top) != 2 {
		t.Fatalf("len(top) = %d, want 2", len(top))
	}
	if top[0].ClientIP != "10.0.0.10" || top[0].Queries != 3 || top[0].Hits != 2 || top[0].DeviceName != "laptop" {
		t.Fatalf("top[0] = %+v, want 10.0.0.10 (3 q, 2 hits, laptop)", top[0])
	}
	if top[1].ClientIP != "10.0.0.20" || top[1].Queries != 2 || top[1].Hits != 0 || top[1].DeviceName != "phone" {
		t.Fatalf("top[1] = %+v, want 10.0.0.20 (2 q, 0 hits, phone)", top[1])
	}
}

func TestClientStatsTracker_HydrateAndBucketCap(t *testing.T) {
	t.Parallel()

	tr := newClientStatsTracker()
	now := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)

	events := []QueryEvent{
		{Timestamp: now.Add(-30 * time.Hour), ClientIP: "10.0.0.1", DeviceName: "too-old", Status: "HIT"},
		{Timestamp: now.Add(-2 * time.Hour), ClientIP: "10.0.0.2", DeviceName: "nas", Status: "HIT"},
		{Timestamp: now.Add(-1 * time.Hour), ClientIP: "10.0.0.2", DeviceName: "nas", Status: "PASS"},
	}
	tr.Hydrate(events, now)

	top := tr.Top24h(now, 8)
	if len(top) != 1 || top[0].ClientIP != "10.0.0.2" || top[0].Queries != 2 || top[0].Hits != 1 {
		t.Fatalf("hydrated top = %+v, want single 10.0.0.2 with 2 queries / 1 hit", top)
	}

	// Verify per-hour cardinality cap prevents unbounded memory growth.
	trCap := newClientStatsTracker()
	for i := range maxTrackedClientsPerHour + 25 {
		trCap.Record(now, fmt.Sprintf("10.0.%d.%d", i/250, i%250+1), "", "PASS")
	}
	all := trCap.Top24h(now, maxTrackedClientsPerHour+50)
	if len(all) != maxTrackedClientsPerHour {
		t.Fatalf("capped len = %d, want %d", len(all), maxTrackedClientsPerHour)
	}
}
