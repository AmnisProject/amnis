// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keenetic

import (
	"context"
	"errors"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
)

func TestDisableWANIPv6_TargetsPPPoEInterfaces(t *testing.T) {
	t.Parallel()

	t.Run("disables PPPoE interfaces only", func(t *testing.T) {
		t.Parallel()
		client := rcitest.NewMockClient()
		client.GetInterfacesFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
			return []rci.InterfaceStatus{
				{ID: "Bridge0", Type: "Bridge"},
				{ID: "PPPoE0", Type: "PPPoE"},
				{ID: "Wireguard0", Type: "Wireguard"},
			}, nil
		}
		var disabled []string
		client.DisableIPv6Func = func(_ context.Context, iface string) error {
			disabled = append(disabled, iface)
			return nil
		}

		DisableWANIPv6(context.Background(), client)

		if len(disabled) != 1 || disabled[0] != "PPPoE0" {
			t.Fatalf("expected DisableIPv6 called only for PPPoE0, got %v", disabled)
		}
	})

	t.Run("falls back to PPPoE0 when GetInterfaces fails", func(t *testing.T) {
		t.Parallel()
		client := rcitest.NewMockClient()
		client.GetInterfacesFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
			return nil, errors.New("rci busy")
		}
		var disabled []string
		client.DisableIPv6Func = func(_ context.Context, iface string) error {
			disabled = append(disabled, iface)
			return nil
		}

		DisableWANIPv6(context.Background(), client)

		if len(disabled) != 1 || disabled[0] != "PPPoE0" {
			t.Fatalf("expected fallback DisableIPv6(PPPoE0), got %v", disabled)
		}
	})
}

func TestDeprovisionServiceWithOptions_SelectiveRestore(t *testing.T) {
	t.Parallel()

	t.Run("preserves router DoH and IPv6 when disabled in options", func(t *testing.T) {
		t.Parallel()
		client := rcitest.NewMockClient()

		DeprovisionServiceWithOptions(context.Background(), client, "Bridge0", nil, DeprovisionOptions{
			ClearDoH:    false,
			RestoreIPv6: false,
		})

		if client.Calls["ConfigureDoH"] != 0 {
			t.Errorf("expected ConfigureDoH not called, got %d", client.Calls["ConfigureDoH"])
		}
		if client.Calls["RestoreInterfaceDNS"] != 0 {
			t.Errorf("expected RestoreInterfaceDNS not called without snapshot, got %d", client.Calls["RestoreInterfaceDNS"])
		}
		if client.Calls["SetIPv6State"] != 0 {
			t.Errorf("expected SetIPv6State not called, got %d", client.Calls["SetIPv6State"])
		}
		if client.Calls["Save"] != 1 {
			t.Errorf("expected Save called once, got %d", client.Calls["Save"])
		}
	})

	t.Run("default DeprovisionService restores DoH, bridge DNS, and IPv6", func(t *testing.T) {
		t.Parallel()
		client := rcitest.NewMockClient()

		DeprovisionService(context.Background(), client, "Bridge0", []string{"192.168.1.50"})

		if client.Calls["ConfigureDoH"] != 1 {
			t.Errorf("expected ConfigureDoH called once, got %d", client.Calls["ConfigureDoH"])
		}
		if client.Calls["RestoreInterfaceDNS"] != 1 {
			t.Errorf("expected RestoreInterfaceDNS called once, got %d", client.Calls["RestoreInterfaceDNS"])
		}
		if client.Calls["SetIPv6State"] != 1 {
			t.Errorf("expected SetIPv6State called once, got %d", client.Calls["SetIPv6State"])
		}
	})
}
