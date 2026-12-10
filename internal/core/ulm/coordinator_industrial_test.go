// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// mockFetcher implements SourceFetcher for coordinator testing.
type mockFetcher struct {
	data string
}

func (m *mockFetcher) Fetch(ctx context.Context, p *Provider) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(m.data)), nil
}

func TestCoordinator_AtomicSwap_Industrial(t *testing.T) {
	// 1. Setup
	logger := slog.Default()
	initialEngine := NewRadixEngine(logger)
	fetcher := &mockFetcher{data: "google.com\nyoutube.com"}
	norm := NewNormalizer()

	// Use temporary directory for cache
	cacheDir := t.TempDir()
	cache := NewCacheManager(cacheDir, logger)

	coord := NewCoordinator(initialEngine, NewL3Engine(), fetcher, norm, cache, logger)
	coord.RegisterProvider(&Provider{ID: "test-1", Name: "Test", URL: "http://test", RouteID: 1})

	// 2. Stress Test: Match while Swapping
	ctx := context.Background()
	done := make(chan bool)
	const workers = 100

	var wg sync.WaitGroup
	wg.Add(workers)

	// Start readers
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
					engine := coord.GetActiveEngine()
					if engine == nil {
						t.Error("Active engine is nil during swap")
						return
					}
					_, _ = engine.Match("google.com")
				}
			}
		}()
	}

	// Trigger Swap
	err := coord.RefreshAll(ctx, func() Engine { return NewRadixEngine(logger) })
	if err != nil {
		t.Fatalf("RefreshAll failed: %v", err)
	}

	close(done)
	wg.Wait()
}

func TestCoordinator_Registration_Uniqueness(t *testing.T) {
	coord := NewCoordinator(NewRadixEngine(nil), NewL3Engine(), nil, nil, nil, nil)

	p1 := &Provider{ID: "p1", Name: "A"}
	p2 := &Provider{ID: "p1", Name: "B"} // Duplicate ID

	coord.RegisterProvider(p1)
	coord.RegisterProvider(p2)

	coord.mu.RLock()
	defer coord.mu.RUnlock()

	if len(coord.providers) != 1 {
		t.Errorf("Registry should overwrite duplicate IDs, got size %d", len(coord.providers))
	}
	if coord.providers["p1"].Name != "B" {
		t.Error("Registry failed to update existing provider")
	}
}

type recordingIPSetSink struct {
	mu      sync.Mutex
	setName string
	entries []string
}

func (r *recordingIPSetSink) AddBatch(_ context.Context, name string, entries []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.setName = name
	r.entries = append([]string(nil), entries...)
	return nil
}

func TestCoordinator_L3CIDRInjectionOnRefreshAndBoot(t *testing.T) {
	t.Parallel()
	fetcher := &mockFetcher{data: "example.com\n198.51.100.0/24\n203.0.113.5\n198.51.100.0/24\n"}
	cacheDir := t.TempDir()
	sink := &recordingIPSetSink{}

	coord := NewCoordinator(NewRadixEngine(nil), NewL3Engine(), fetcher, NewNormalizer(), NewCacheManager(cacheDir, nil), nil)
	coord.SetIPSetSink(sink, "amnis_unlock")
	coord.RegisterProvider(&Provider{ID: "cidr-prov", Name: "CIDR", RouteID: RouteDefault})

	if err := coord.RefreshAll(context.Background(), func() Engine { return NewRadixEngine(nil) }); err != nil {
		t.Fatalf("RefreshAll: %v", err)
	}
	if sink.setName != "amnis_unlock" || len(sink.entries) != 2 {
		t.Fatalf("expected 2 deduplicated CIDRs injected into amnis_unlock, got set=%q entries=%v", sink.setName, sink.entries)
	}

	// Verify cold Boot from shadow cache also populates L3 CIDRs into ipset.
	bootSink := &recordingIPSetSink{}
	coord2 := NewCoordinator(NewRadixEngine(nil), NewL3Engine(), fetcher, NewNormalizer(), NewCacheManager(cacheDir, nil), nil)
	coord2.SetIPSetSink(bootSink, "amnis_unlock")
	coord2.RegisterProvider(&Provider{ID: "cidr-prov", Name: "CIDR", RouteID: RouteDefault})

	if err := coord2.Boot(context.Background(), func() Engine { return NewRadixEngine(nil) }); err != nil {
		t.Fatalf("Boot: %v", err)
	}
	if len(bootSink.entries) != 2 {
		t.Fatalf("expected 2 CIDRs restored on Boot, got %v", bootSink.entries)
	}
}

func TestCoordinator_RefreshAll_LogsTotalEntries(t *testing.T) {
	t.Parallel()

	var logBuf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logBuf, nil))
	fetcher := &mockFetcher{data: "example.com\ncursor.com\nclaude.ai\n"}

	coord := NewCoordinator(NewRadixEngine(log), NewL3Engine(), fetcher, NewNormalizer(), NewCacheManager(t.TempDir(), log), log)
	coord.RegisterProvider(&Provider{ID: "ai-dev", Name: "AI Dev", RouteID: RouteDefault})

	if err := coord.RefreshAll(context.Background(), func() Engine { return NewRadixEngine(log) }); err != nil {
		t.Fatalf("RefreshAll() error = %v", err)
	}

	out := logBuf.String()
	if !strings.Contains(out, "entries=3") {
		t.Errorf("expected RefreshAll log to report entries=3, got: %s", out)
	}
}
