// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

type mockProvider struct {
	id string
	fn func(ctx context.Context, s *Snapshot)
}

func (m *mockProvider) ID() string                               { return m.id }
func (m *mockProvider) Provide(ctx context.Context, s *Snapshot) { m.fn(ctx, s) }

func TestHub_Basic(t *testing.T) {
	l := logger.NewDiscard()
	hub := NewHub(l)

	hub.Register(&mockProvider{id: "net", fn: func(_ context.Context, s *Snapshot) { s.Network.VPNActive = true }})
	hub.Register(&mockProvider{id: "sys", fn: func(_ context.Context, s *Snapshot) { s.System.MemoryUsedMB = 128 }})

	hub.Refresh(context.Background())
	latest := hub.Latest()

	if !latest.Network.VPNActive {
		t.Error("expected VPNActive=true")
	}
	if latest.System.MemoryUsedMB != 128 {
		t.Errorf("expected 128 MB memory, got %d", latest.System.MemoryUsedMB)
	}
}

func TestHub_PanicResilience(t *testing.T) {
	l := logger.NewDiscard()
	hub := NewHub(l)
	hub.Register(&mockProvider{id: "bad-actor", fn: func(_ context.Context, _ *Snapshot) { panic("boom") }})
	hub.Register(&mockProvider{id: "good-actor", fn: func(_ context.Context, s *Snapshot) { s.Intelligence.IPSetCount = 42 }})

	hub.Refresh(context.Background())
	if got := hub.Latest().Intelligence.IPSetCount; got != 42 {
		t.Errorf("expected IPSetCount=42, got %d", got)
	}
}

func TestHub_Concurrency(t *testing.T) {
	l := logger.NewDiscard()
	hub := NewHub(l)
	hub.Register(&mockProvider{id: "atomic-test", fn: func(_ context.Context, s *Snapshot) { s.Intelligence.IPSetCount = 7 }})

	ctx := context.Background()
	done := make(chan bool, 100)
	for range 50 {
		go func() {
			for range 100 {
				hub.Refresh(ctx)
			}
			done <- true
		}()
		go func() {
			for range 100 {
				_ = hub.Latest()
			}
			done <- true
		}()
	}
	for range 100 {
		<-done
	}
}

func TestHub_TickLoop_StopsOnContextCancel(t *testing.T) {
	l := logger.NewDiscard()
	hub := NewHub(l)

	var calls atomic.Int64
	refreshed := make(chan struct{}, 8)
	hub.Register(&mockProvider{id: "counter", fn: func(_ context.Context, s *Snapshot) {
		s.Intelligence.IPSetCount = int(calls.Add(1))
		select {
		case refreshed <- struct{}{}:
		default:
		}
	}})

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		hub.TickLoop(ctx, 10*time.Millisecond)
		close(done)
	}()

	for range 2 {
		select {
		case <-refreshed:
		case <-time.After(500 * time.Millisecond):
			t.Fatal("timed out waiting for TickLoop refreshes")
		}
	}
	cancel()

	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("TickLoop did not return after context cancel")
	}

	if calls.Load() < 2 {
		t.Errorf("expected >= 2 refreshes, got %d", calls.Load())
	}
	if hub.Latest().Intelligence.IPSetCount == 0 {
		t.Error("Latest snapshot not primed by TickLoop")
	}
}

func TestHub_TickLoop_PrimeRefreshFiresImmediately(t *testing.T) {
	l := logger.NewDiscard()
	hub := NewHub(l)

	var calls atomic.Int64
	primed := make(chan struct{}, 1)
	hub.Register(&mockProvider{id: "primer", fn: func(_ context.Context, _ *Snapshot) {
		calls.Add(1)
		select {
		case primed <- struct{}{}:
		default:
		}
	}})

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		hub.TickLoop(ctx, 10*time.Second)
		close(done)
	}()

	select {
	case <-primed:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for prime refresh")
	}
	cancel()

	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("TickLoop did not exit after cancel")
	}

	if calls.Load() != 1 {
		t.Errorf("prime refresh count = %d, want 1", calls.Load())
	}
}
