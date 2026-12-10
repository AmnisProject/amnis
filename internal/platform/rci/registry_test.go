// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci_test

import (
	"context"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/rci/flex"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
)

func TestInterfaceRegistry(t *testing.T) {
	t.Parallel()

	mock := rcitest.NewMockClient()
	mock.GetInterfaceSnapshotFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
		return []rci.InterfaceStatus{
			{ID: "Bridge0", Traits: []string{"Bridge", "LAN"}},
			{ID: "ISP", Traits: []string{"Global", "Connected"}, Global: flex.Bool(true), Connected: flex.Bool(true)},
			{ID: "Amnis_WG", Description: "Amnis Tunnel", Traits: []string{"Wireguard"}},
		}, nil
	}

	registry := rci.NewInterfaceRegistry(mock)
	if err := registry.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}
	if len(registry.All()) != 3 {
		t.Errorf("expected 3 interfaces, got %d", len(registry.All()))
	}
	wg := registry.FindByTrait("Wireguard")
	if len(wg) != 1 || wg[0].ID != "Amnis_WG" {
		t.Errorf("FindByTrait(Wireguard) = %+v", wg)
	}
	wans := registry.GetWANs()
	if len(wans) != 1 || wans[0].ID != "ISP" {
		t.Errorf("GetWANs() = %+v", wans)
	}
}
