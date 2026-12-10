// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keeneticvpn

import (
	"context"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

func TestNativeProvisioner_Lifecycle_Industrial(t *testing.T) {
	l := logger.NewDiscard()
	client := rcitest.NewMockClient()
	stack := netstacktest.NewMockManager()

	p := NewNativeProvisioner("test-vpn", client, stack, l)

	t.Run("Initial Status", func(t *testing.T) {
		if p.Status() != supervisor.StatusInactive {
			t.Errorf("Expected Inactive, got %v", p.Status())
		}
	})

	t.Run("Start and Provision", func(t *testing.T) {
		p.SetConfig(&parsers.TransportConfig{Name: "Warp"})

		err := p.Start(context.Background())
		if err != nil {
			t.Fatalf("Start failed: %v", err)
		}

		// Verify RCI interaction via universal mock
		if client.Calls["EnsureInterface"] != 1 {
			t.Error("Provisioner failed to call EnsureInterface")
		}

		// Verify Netstack interaction
		if len(stack.PBRMock.Applied) != 1 {
			t.Error("Provisioner failed to apply PBR policy")
		}

		if p.Status() != supervisor.StatusRunning {
			t.Errorf("Expected Running, got %v", p.Status())
		}
	})

	t.Run("Graceful Teardown", func(t *testing.T) {
		err := p.Stop(context.Background())
		if err != nil {
			t.Fatalf("Stop failed: %v", err)
		}

		if stack.PBRMock.Cleanups != 1 {
			t.Error("Teardown failed to cleanup PBR rules")
		}

		if p.Status() != supervisor.StatusInactive {
			t.Errorf("Expected Inactive, got %v", p.Status())
		}
	})
}

func TestNativeProvisioner_ResolvesKernelInterfaceName(t *testing.T) {
	l := logger.NewDiscard()
	client := rcitest.NewMockClient()
	client.GetInterfacesFunc = func(ctx context.Context) ([]rci.InterfaceStatus, error) {
		return []rci.InterfaceStatus{
			{ID: "Amnis_Warp", Type: TypeWireguard, Index: 2},
		}, nil
	}
	stack := netstacktest.NewMockManager()

	p := NewNativeProvisioner("test-vpn", client, stack, l)
	p.SetConfig(&parsers.TransportConfig{Name: "Warp"})

	if err := p.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	if len(stack.PBRMock.Applied) != 1 {
		t.Fatalf("expected 1 PBR apply call, got %d", len(stack.PBRMock.Applied))
	}
	if stack.PBRMock.Applied[0].Interface != "nwg2" {
		t.Errorf("expected resolved kernel interface nwg2, got %s", stack.PBRMock.Applied[0].Interface)
	}
}
