// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"path/filepath"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func TestRunDNSBuiltInDoHAndZones(t *testing.T) {
	tmpCfg := filepath.Join(t.TempDir(), "amnis.json")
	mgr := config.NewManager(logger.NewDiscard()).WithPath(tmpCfg)
	if _, err := mgr.Load(""); err != nil {
		t.Fatalf("load default: %v", err)
	}

	if err := runDNS([]string{"doh-builtin", "on"}, mgr.Get(), mgr); err != nil {
		t.Fatalf("doh-builtin on failed: %v", err)
	}
	if !mgr.Get().DNS.BuiltInDoH {
		t.Fatal("expected BuiltInDoH=true")
	}

	if err := runDNS([]string{"zone", "add", "Corp.Local.", "10.50.0.53"}, mgr.Get(), mgr); err != nil {
		t.Fatalf("zone add failed: %v", err)
	}
	zones := mgr.Get().DNS.SplitZones
	if len(zones) != 1 || zones[0].Domain != "corp.local" || zones[0].Upstream != "10.50.0.53:53" {
		t.Fatalf("unexpected split zones: %+v", zones)
	}

	// Updating same zone replaces upstream in place.
	if err := runDNS([]string{"zone", "add", "corp.local", "10.50.0.54:5353"}, mgr.Get(), mgr); err != nil {
		t.Fatalf("zone update failed: %v", err)
	}
	zones = mgr.Get().DNS.SplitZones
	if len(zones) != 1 || zones[0].Upstream != "10.50.0.54:5353" {
		t.Fatalf("expected in-place update, got %+v", zones)
	}

	if err := runDNS([]string{"zone", "del", "corp.local"}, mgr.Get(), mgr); err != nil {
		t.Fatalf("zone del failed: %v", err)
	}
	if len(mgr.Get().DNS.SplitZones) != 0 {
		t.Fatalf("expected empty zones after del, got %+v", mgr.Get().DNS.SplitZones)
	}
}
