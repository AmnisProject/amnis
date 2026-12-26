// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package diag

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestParseTraceMeta(t *testing.T) {
	t.Parallel()
	ip, loc, colo := parseTraceMeta("fl=12f\nip=198.51.100.42\nloc=NL\ncolo=AMS\n")
	if ip != "198.51.100.42" || loc != "NL" || colo != "AMS" {
		t.Fatalf("unexpected trace meta: ip=%q loc=%q colo=%q", ip, loc, colo)
	}
}

func TestProbeTunnelLatency_RejectsEmptyOrMissingInterface(t *testing.T) {
	t.Parallel()
	if _, err := ProbeTunnelLatency(t.Context(), ""); err == nil {
		t.Fatal("expected error for empty iface")
	}
	if _, err := ProbeTunnelLatency(t.Context(), "nonexistent-awg99"); err == nil {
		t.Fatal("expected error for missing iface")
	}
}

func TestProbeTCPTarget_LocalLoopback(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		if c, aErr := ln.Accept(); aErr == nil {
			_ = c.Close()
		}
	}()

	res := probeTCPTarget(t.Context(), &net.Dialer{Timeout: time.Second}, latencyTarget{
		name: "Local",
		addr: ln.Addr().String(),
	})
	if !res.OK || res.LatencyMs < 1 || res.Host != "127.0.0.1" {
		t.Fatalf("unexpected TCP probe result: %+v", res)
	}
}

func TestShortDialErr_Timeout(t *testing.T) {
	t.Parallel()
	if got := shortDialErr(context.DeadlineExceeded); got != "timeout" {
		t.Fatalf("got %q, want timeout", got)
	}
}
