// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/core/dns"
)

func TestHydrateRecentDNSFromLog(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "amnis-queries.log")
	content := "" +
		`time=2026-12-28T15:05:31.100Z level=INFO msg="ignored system line" component=dns-bridge` + "\n" +
		`time=2026-12-28T15:05:32.200Z level=INFO msg="dns query processed" component=dns-query op=dns-snoop client=192.168.22.13 device="iPhone 16" domain=youtube.com. status=HIT list="Amnis YouTube Full" upstream=127.0.0.1:53 ips=142.250.74.14,142.250.74.46 route_id=2 took=24.5ms` + "\n" +
		`time=2026-12-28T15:05:33.300Z level=INFO msg="dns query processed" component=dns-query op=dns-snoop-tcp client=192.168.22.14 domain=chatgpt.com. status=PASS took=1.2ms` + "\n"
	if err := os.WriteFile(logPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write query log: %v", err)
	}

	events := hydrateRecentDNSFromLog(logPath, 10)
	if len(events) != 2 {
		t.Fatalf("expected 2 hydrated events, got %d", len(events))
	}
	if events[0].Domain != "youtube.com" || events[0].Proto != "udp" || events[0].Status != "HIT" || events[0].TookUs != 24500 {
		t.Errorf("unexpected event[0]: %+v", events[0])
	}
	if events[0].DeviceName != "iPhone 16" || events[0].ListName != "Amnis YouTube Full" || events[0].Upstream != "127.0.0.1:53" || events[0].RouteID != 2 || len(events[0].IPs) != 2 || events[0].IPs[0] != "142.250.74.14" {
		t.Errorf("expected full hydrated metadata (BUG-17), got %+v", events[0])
	}
	if events[1].Domain != "chatgpt.com" || events[1].Proto != "tcp" || events[1].Status != "PASS" || events[1].TookUs != 1200 {
		t.Errorf("unexpected event[1]: %+v", events[1])
	}

	broker := NewSSEBroker()
	broker.Hydrate(events)
	if !broker.IsHydratedOnly() {
		t.Error("expected IsHydratedOnly=true right after Hydrate")
	}
	recent := broker.RecentDNS()
	if len(recent) != 2 || recent[0].Domain != "chatgpt.com" || recent[1].Domain != "youtube.com" {
		t.Fatalf("expected newest-first order, got %+v", recent)
	}

	broker.PublishDNS(&dns.QueryEvent{Timestamp: time.Now(), Domain: "live.example", Status: "HIT", Proto: "udp"})
	if broker.IsHydratedOnly() {
		t.Error("expected IsHydratedOnly=false after live PublishDNS")
	}
}

func TestSSEBroker_EvictsOldestSubscriberAtCap(t *testing.T) {
	t.Parallel()
	broker := NewSSEBroker()

	type subEntry struct {
		evicted <-chan struct{}
		unsub   func()
	}
	subs := make([]subEntry, 0, maxSSESubs+1)
	for range maxSSESubs {
		_, evicted, unsub := broker.subscribeWithEvict()
		subs = append(subs, subEntry{evicted: evicted, unsub: unsub})
	}
	defer func() {
		for _, s := range subs {
			s.unsub()
		}
	}()

	// Subscribing one more beyond maxSSESubs must evict the oldest subscriber (index 0).
	_, newestEvicted, newestUnsub := broker.subscribeWithEvict()
	defer newestUnsub()

	select {
	case <-subs[0].evicted:
	default:
		t.Fatal("expected oldest SSE subscriber to be evicted when cap exceeded")
	}
	select {
	case <-subs[1].evicted:
		t.Fatal("second subscriber should still be active")
	case <-newestEvicted:
		t.Fatal("newest subscriber should still be active")
	default:
	}
}
