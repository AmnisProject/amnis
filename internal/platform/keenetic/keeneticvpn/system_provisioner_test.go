// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keeneticvpn

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/rci/flex"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
)

func TestSystemProvisioner_LifecycleDoesNotMutateRCI(t *testing.T) {
	t.Parallel()

	l := logger.NewDiscard()
	client := rcitest.NewMockClient()
	client.GetInterfacesFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
		return []rci.InterfaceStatus{
			{ID: "Wireguard0", Type: TypeWireguard, Index: 0, Connected: flex.Bool(true)},
		}, nil
	}
	stack := netstacktest.NewMockManager()

	p := NewSystemProvisioner("default", "Wireguard0", "nwg0", client, stack, l)
	p.SetRouteID(2)

	// Compile-time check that SystemProvisioner satisfies both Payload and PBRRecoverer.
	var _ supervisor.Payload = p
	var _ supervisor.PBRRecoverer = p

	if err := p.PreStart(context.Background()); err != nil {
		t.Fatalf("PreStart failed: %v", err)
	}
	if err := p.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if p.Status() != supervisor.StatusRunning {
		t.Fatalf("expected StatusRunning, got %v", p.Status())
	}

	wantPol := config.ResolveRoutePolicy(2)
	if len(stack.PBRMock.Applied) != 1 {
		t.Fatalf("expected 1 PBR apply, got %d", len(stack.PBRMock.Applied))
	}
	gotPBR := stack.PBRMock.Applied[0]
	if gotPBR.Interface != "nwg0" || gotPBR.TableID != wantPol.TableID || gotPBR.Fwmark != wantPol.Fwmark {
		t.Errorf("unexpected PBR config: %+v (want iface=nwg0, table=%d, fwmark=0x%x)", gotPBR, wantPol.TableID, wantPol.Fwmark)
	}

	if err := p.Probe(context.Background()); err != nil {
		t.Errorf("Probe should succeed when Wireguard0 is connected: %v", err)
	}

	if err := p.ReconcilePBR(context.Background()); err != nil {
		t.Fatalf("ReconcilePBR failed: %v", err)
	}
	if len(stack.PBRMock.Applied) != 2 {
		t.Errorf("expected 2 PBR applies after ReconcilePBR, got %d", len(stack.PBRMock.Applied))
	}

	if err := p.Stop(context.Background()); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if p.Status() != supervisor.StatusInactive {
		t.Errorf("expected StatusInactive after Stop, got %v", p.Status())
	}
	if stack.PBRMock.Cleanups != 0 {
		t.Errorf("per-tunnel Stop must not wipe global PBR chains/sibling tunnels, got %d cleanups", stack.PBRMock.Cleanups)
	}

	if client.Calls["EnsureInterface"] != 0 {
		t.Errorf("SystemProvisioner must not call EnsureInterface, got %d", client.Calls["EnsureInterface"])
	}
	if client.Calls["DeleteInterface"] != 0 {
		t.Errorf("SystemProvisioner must not call DeleteInterface, got %d", client.Calls["DeleteInterface"])
	}
}

func TestSystemProvisioner_ProbeDisconnectedAndKernelFallback(t *testing.T) {
	t.Parallel()

	l := logger.NewDiscard()
	stack := netstacktest.NewMockManager()

	t.Run("rci disconnected returns error", func(t *testing.T) {
		t.Parallel()
		client := rcitest.NewMockClient()
		client.GetInterfacesFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
			return []rci.InterfaceStatus{
				{ID: "Wireguard0", Type: TypeWireguard, Index: 0, Connected: flex.Bool(false)},
			}, nil
		}
		p := NewSystemProvisioner("default", "Wireguard0", "nwg0", client, stack, l)
		if err := p.Probe(context.Background()); err == nil {
			t.Fatal("expected error when Wireguard0 is disconnected")
		}
	})

	t.Run("kernel fallback checks net.FlagUp", func(t *testing.T) {
		t.Parallel()
		p := NewSystemProvisioner("default", "", "nwg0", nil, stack, l)
		p.ifaceLookup = func(name string) (*net.Interface, error) {
			if name != "nwg0" {
				return nil, errors.New("not found")
			}
			return &net.Interface{Name: "nwg0", Flags: net.FlagUp}, nil
		}
		if err := p.Probe(context.Background()); err != nil {
			t.Fatalf("expected Probe success for UP netdev: %v", err)
		}

		p.ifaceLookup = func(_ string) (*net.Interface, error) {
			return &net.Interface{Name: "nwg0", Flags: 0}, nil
		}
		if err := p.Probe(context.Background()); err == nil {
			t.Fatal("expected error for DOWN netdev")
		}
	})
}
