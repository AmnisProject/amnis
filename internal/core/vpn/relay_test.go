// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

func TestEffectiveTransportConfig(t *testing.T) {
	t.Parallel()

	orig := &parsers.TransportConfig{
		Name:     "Edge",
		Endpoint: "198.51.100.10:51820",
	}

	gotNil, err := EffectiveTransportConfig(orig, nil)
	if err != nil {
		t.Fatalf("nil relay failed: %v", err)
	}
	if gotNil.Endpoint != orig.Endpoint {
		t.Errorf("Endpoint = %q, want %q", gotNil.Endpoint, orig.Endpoint)
	}

	disabled := &config.RelayConfig{Enabled: false, Host: "203.0.113.50", Port: 62000}
	gotOff, err := EffectiveTransportConfig(orig, disabled)
	if err != nil {
		t.Fatalf("disabled relay failed: %v", err)
	}
	if gotOff.Endpoint != orig.Endpoint {
		t.Errorf("disabled relay overrode Endpoint to %q", gotOff.Endpoint)
	}

	enabled := &config.RelayConfig{Enabled: true, Host: "203.0.113.50", Port: 62000}
	gotOn, err := EffectiveTransportConfig(orig, enabled)
	if err != nil {
		t.Fatalf("enabled relay failed: %v", err)
	}
	if gotOn.Endpoint != "203.0.113.50:62000" {
		t.Errorf("enabled relay Endpoint = %q, want 203.0.113.50:62000", gotOn.Endpoint)
	}
	if orig.Endpoint != "198.51.100.10:51820" {
		t.Fatalf("EffectiveTransportConfig mutated original TransportConfig: %q", orig.Endpoint)
	}

	bad := &config.RelayConfig{Enabled: true, Host: "203.0.113.50", Port: 0}
	if _, err := EffectiveTransportConfig(orig, bad); err == nil {
		t.Fatal("expected error for enabled relay with port 0")
	}
}

func TestFormatConnectionPath(t *testing.T) {
	t.Parallel()

	if got := FormatConnectionPath("198.51.100.10:51820", nil); got != "198.51.100.10:51820" {
		t.Errorf("direct path = %q", got)
	}
	on := &config.RelayConfig{Enabled: true, Host: "203.0.113.50", Port: 62000}
	if got := FormatConnectionPath("198.51.100.10:51820", on); got != "relay 203.0.113.50:62000 -> 198.51.100.10:51820" {
		t.Errorf("relay on path = %q", got)
	}
	off := &config.RelayConfig{Enabled: false, Host: "203.0.113.50", Port: 62000}
	if got := FormatConnectionPath("198.51.100.10:51820", off); got != "198.51.100.10:51820 (relay off)" {
		t.Errorf("relay off path = %q", got)
	}
}
