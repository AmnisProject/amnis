// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
)

func TestRunDevices_SetAndReset(t *testing.T) {
	t.Parallel()

	log := logger.NewDiscard()
	cfgPath := filepath.Join(t.TempDir(), "amnis.json")
	mgr := config.NewManager(log).WithPath(cfgPath)
	cfg, err := mgr.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	client := rcitest.NewMockClient()
	netMgr := netstacktest.NewMockManager()

	if err := runDevices(context.Background(), []string{"set", "AA:BB:CC:DD:EE:01", "full", "--route", "2", "--name", "AppleTV"}, cfg, mgr, client, netMgr, log); err != nil {
		t.Fatalf("devices set full failed: %v", err)
	}
	updated := mgr.Get()
	if len(updated.Devices) != 1 || updated.Devices[0].MAC != "aa:bb:cc:dd:ee:01" || updated.Devices[0].Mode != config.DeviceModeFullVPN || updated.Devices[0].RouteID != 2 {
		t.Fatalf("unexpected devices after set: %+v", updated.Devices)
	}

	if err := runDevices(context.Background(), []string{"set", "aa:bb:cc:dd:ee:01", "direct"}, updated, mgr, client, netMgr, log); err != nil {
		t.Fatalf("devices set direct failed: %v", err)
	}
	updated = mgr.Get()
	if len(updated.Devices) != 1 || updated.Devices[0].Mode != config.DeviceModeDirect {
		t.Fatalf("expected direct mode, got %+v", updated.Devices)
	}

	if err := runDevices(context.Background(), []string{"reset", "aa:bb:cc:dd:ee:01"}, updated, mgr, client, netMgr, log); err != nil {
		t.Fatalf("devices reset failed: %v", err)
	}
	if len(mgr.Get().Devices) != 0 {
		t.Fatalf("expected empty devices after reset, got %+v", mgr.Get().Devices)
	}
}
