// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import (
	"context"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func TestRingBuffer_WrapAroundOrder(t *testing.T) {
	t.Parallel()

	rb := NewRingBuffer(3)
	for i := int64(1); i <= 5; i++ {
		rb.Push(&MetricPoint{TimestampUnix: i, RSSKB: int(i * 100)})
	}
	pts := rb.Snapshot()
	if len(pts) != 3 {
		t.Fatalf("got %d points, want 3", len(pts))
	}
	if pts[0].TimestampUnix != 3 || pts[1].TimestampUnix != 4 || pts[2].TimestampUnix != 5 {
		t.Fatalf("unexpected ring order: %+v", pts)
	}
}

func TestHubHistoryAndDNSProvider(t *testing.T) {
	t.Parallel()

	hub := NewHub(logger.NewDiscard())
	if len(hub.History()) != 0 {
		t.Fatal("expected empty history when disabled")
	}

	var total uint64 = 10
	dnsProv := NewDNSProvider(func() (uint64, uint64, uint64, uint64) {
		return total, 4, 1, 2
	})
	hub.Register(dnsProv)
	hub.EnableHistory(4)
	hub.Refresh(context.Background())

	dnsProv.mu.Lock()
	dnsProv.prevAt = time.Now().Add(-1 * time.Second)
	dnsProv.mu.Unlock()
	total = 30
	hub.Refresh(context.Background())

	snap := hub.Latest()
	if snap.DNS.QueriesTotal != 30 || snap.DNS.HitsTotal != 4 || snap.DNS.QPS <= 0 {
		t.Fatalf("unexpected DNS snapshot: %+v", snap.DNS)
	}
	hist := hub.History()
	if len(hist) != 2 {
		t.Fatalf("expected 2 history points, got %d", len(hist))
	}
}
