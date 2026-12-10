// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
)

func TestEvaluateHandshakeFreshness(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		status    uapiPeerStatus
		startedAt time.Time
		wantStale bool
	}{
		{
			name:      "fresh handshake within threshold",
			status:    uapiPeerStatus{LastHandshakeSec: now.Add(-90 * time.Second).Unix(), RxBytes: 1024, TxBytes: 2048},
			startedAt: now.Add(-10 * time.Minute),
			wantStale: false,
		},
		{
			name:      "handshake at exact threshold boundary",
			status:    uapiPeerStatus{LastHandshakeSec: now.Add(-defaultHandshakeMaxStale).Unix()},
			startedAt: now.Add(-10 * time.Minute),
			wantStale: false,
		},
		{
			name:      "stale handshake beyond threshold",
			status:    uapiPeerStatus{LastHandshakeSec: now.Add(-5 * time.Minute).Unix(), RxBytes: 100, TxBytes: 500},
			startedAt: now.Add(-10 * time.Minute),
			wantStale: true,
		},
		{
			name:      "no handshake yet within startup grace",
			status:    uapiPeerStatus{LastHandshakeSec: 0},
			startedAt: now.Add(-2 * time.Minute),
			wantStale: false,
		},
		{
			name:      "no handshake established after startup grace",
			status:    uapiPeerStatus{LastHandshakeSec: 0},
			startedAt: now.Add(-4 * time.Minute),
			wantStale: true,
		},
		{
			name:      "no handshake with zero startedAt does not false-trigger",
			status:    uapiPeerStatus{LastHandshakeSec: 0},
			startedAt: time.Time{},
			wantStale: false,
		},
		{
			name:      "clock skew backward does not false-trigger",
			status:    uapiPeerStatus{LastHandshakeSec: now.Add(2 * time.Minute).Unix()},
			startedAt: now.Add(-10 * time.Minute),
			wantStale: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := evaluateHandshakeFreshness(tc.status, tc.startedAt, now, defaultHandshakeMaxStale, defaultHandshakeStartupGrace)
			if tc.wantStale {
				if !errors.Is(err, ErrStaleHandshake) {
					t.Fatalf("expected ErrStaleHandshake, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}
		})
	}
}

func TestUserspaceProvisioner_ProbeHandshakeViaUAPI(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	t.Run("fresh handshake passes probe", func(t *testing.T) {
		t.Parallel()
		resp := fmt.Sprintf(
			"public_key=abc\nendpoint=198.51.100.10:51820\nlast_handshake_time_sec=%d\nrx_bytes=4096\ntx_bytes=8192\nerrno=0\n\n",
			now.Add(-45*time.Second).Unix(),
		)
		sockPath, _ := startMockUAPIServer(t, resp)

		p := NewUserspaceProvisioner("awg-test", netstacktest.NewMockManager(), logger.NewDiscard())
		p.sockDir = filepath.Dir(sockPath)
		p.startedAt = now.Add(-10 * time.Minute)
		p.nowFn = func() time.Time { return now }

		if err := p.Probe(context.Background()); err != nil {
			t.Fatalf("expected fresh handshake probe to succeed, got %v", err)
		}
	})

	t.Run("stale handshake fails probe with ErrStaleHandshake", func(t *testing.T) {
		t.Parallel()
		resp := fmt.Sprintf(
			"public_key=abc\nendpoint=198.51.100.10:51820\nlast_handshake_time_sec=%d\nrx_bytes=4096\ntx_bytes=8192\nerrno=0\n\n",
			now.Add(-6*time.Minute).Unix(),
		)
		sockPath, _ := startMockUAPIServer(t, resp)

		p := NewUserspaceProvisioner("awg-test", netstacktest.NewMockManager(), logger.NewDiscard())
		p.sockDir = filepath.Dir(sockPath)
		p.startedAt = now.Add(-10 * time.Minute)
		p.nowFn = func() time.Time { return now }

		err := p.Probe(context.Background())
		if !errors.Is(err, ErrStaleHandshake) {
			t.Fatalf("expected ErrStaleHandshake, got %v", err)
		}
	})
}
