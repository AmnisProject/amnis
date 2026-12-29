// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keeneticvpn

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/rci/flex"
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
			{ID: "Wireguard0", Type: TypeWireguard, Index: 0, Description: "User-WG"},
			{ID: "Wireguard2", Type: TypeWireguard, Index: 2, Description: AmnisVPNDescription + ":test-vpn"},
		}, nil
	}
	stack := netstacktest.NewMockManager()

	p := NewNativeProvisioner("test-vpn", client, stack, l)
	p.SetConfig(&parsers.TransportConfig{Name: "Warp"})

	if err := p.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	if p.RCIInterface() != "Wireguard2" {
		t.Fatalf("expected reused RCI interface Wireguard2, got %s", p.RCIInterface())
	}
	if p.KernelInterface() != "nwg2" {
		t.Fatalf("expected resolved kernel interface nwg2, got %s", p.KernelInterface())
	}
	if len(stack.PBRMock.Applied) != 1 || stack.PBRMock.Applied[0].Interface != "nwg2" {
		t.Fatalf("expected PBR applied to nwg2, got %+v", stack.PBRMock.Applied)
	}
}

func TestNativeProvisioner_EmptyINIProfileAllocatesFreeWireguardAndPreservesUserTunnel(t *testing.T) {
	l := logger.NewDiscard()
	client := rcitest.NewMockClient()
	var ensured rci.InterfaceConfig
	var deleted []string

	client.GetInterfacesFunc = func(ctx context.Context) ([]rci.InterfaceStatus, error) {
		ifaces := []rci.InterfaceStatus{
			{ID: "Wireguard0", Type: TypeWireguard, Index: 0, Description: "Personal-WG"},
		}
		if ensured.Name != "" {
			ifaces = append(ifaces, rci.InterfaceStatus{
				ID:          ensured.Name,
				Type:        TypeWireguard,
				Index:       1,
				Description: ensured.Description,
			})
		}
		return ifaces, nil
	}
	client.EnsureInterfaceFunc = func(_ context.Context, cfg rci.InterfaceConfig) error {
		ensured = cfg
		return nil
	}
	client.DeleteInterfaceFunc = func(_ context.Context, name string) error {
		deleted = append(deleted, name)
		return nil
	}
	stack := netstacktest.NewMockManager()

	// Regression for BUG-01: INI .conf produces TransportConfig with empty Name.
	p := NewNativeProvisioner("default", client, stack, l)
	p.SetConfig(&parsers.TransportConfig{Protocol: parsers.ProtoAWG, Endpoint: "198.51.100.1:51820"})

	if err := p.Start(context.Background()); err != nil {
		t.Fatalf("Start with empty cfg.Name failed: %v", err)
	}
	if ensured.Name != "Wireguard1" {
		t.Fatalf("expected free RCI interface Wireguard1, got %q", ensured.Name)
	}
	if ensured.Description != AmnisVPNDescription+":default" {
		t.Fatalf("expected description %q, got %q", AmnisVPNDescription+":default", ensured.Description)
	}
	if p.KernelInterface() != "nwg1" {
		t.Fatalf("expected kernel interface nwg1, got %q", p.KernelInterface())
	}

	if err := p.Stop(context.Background()); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if len(deleted) != 1 || deleted[0] != "Wireguard1" {
		t.Fatalf("expected only Wireguard1 deleted (preserving Wireguard0), got %v", deleted)
	}
}

func TestCleanupOrphanedNativeInterfaces_BUG05(t *testing.T) {
	t.Parallel()
	l := logger.NewDiscard()
	client := rcitest.NewMockClient()
	var deleted []string
	saved := 0

	client.GetInterfacesFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
		return []rci.InterfaceStatus{
			{ID: "Wireguard0", Type: TypeWireguard, Index: 0, Description: "Personal-WG"},
			{ID: "Wireguard1", Type: TypeWireguard, Index: 1, Description: AmnisVPNDescription + ":default"},
			{ID: "Wireguard2", Type: TypeWireguard, Index: 2, Description: AmnisVPNDescription + ":vpn-route-2"},
		}, nil
	}
	client.DeleteInterfaceFunc = func(_ context.Context, name string) error {
		deleted = append(deleted, name)
		return nil
	}
	client.SaveFunc = func(_ context.Context) error {
		saved++
		return nil
	}

	// Switching default -> userspace while vpn-route-2 remains native: remove Wireguard1 only.
	n := CleanupOrphanedNativeInterfaces(context.Background(), client, map[string]struct{}{"vpn-route-2": {}}, l)
	if n != 1 || len(deleted) != 1 || deleted[0] != "Wireguard1" || saved != 1 {
		t.Fatalf("expected only Wireguard1 deleted (saved=1), got n=%d deleted=%v saved=%d", n, deleted, saved)
	}

	// Switching all connections to userspace (nil/empty activeNativeIDs): delete Wireguard1 & Wireguard2, preserve Wireguard0.
	deleted = nil
	n = CleanupOrphanedNativeInterfaces(context.Background(), client, nil, l)
	if n != 2 || len(deleted) != 2 || deleted[0] != "Wireguard1" || deleted[1] != "Wireguard2" {
		t.Fatalf("expected Wireguard1 and Wireguard2 deleted while preserving Wireguard0, got n=%d deleted=%v", n, deleted)
	}
}

func TestResolveOwnedKernelInterface_BUG06(t *testing.T) {
	t.Parallel()
	client := rcitest.NewMockClient()
	client.GetInterfacesFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
		return []rci.InterfaceStatus{
			{ID: "Wireguard0", Type: TypeWireguard, Index: 0, Description: "Personal-WG"},
			{ID: "Wireguard1", Type: TypeWireguard, Index: 1, Description: AmnisVPNDescription + ":default"},
		}, nil
	}

	got, auth := ResolveOwnedKernelInterface(context.Background(), client, "default")
	if !auth || got != "nwg1" {
		t.Fatalf("expected (nwg1, true), got (%q, %v)", got, auth)
	}

	// Non-existent Amnis connID returns authoritative empty so caller never falls back to foreign nwg0.
	got, auth = ResolveOwnedKernelInterface(context.Background(), client, "other")
	if !auth || got != "" {
		t.Fatalf("expected (\"\", true), got (%q, %v)", got, auth)
	}
}

type mockConfigReaderClient struct {
	*rcitest.MockClient
	rcCfg *rci.RunningInterfaceConfig
}

func (m *mockConfigReaderClient) GetInterfaceConfig(_ context.Context, _ string) (*rci.RunningInterfaceConfig, error) {
	return m.rcCfg, nil
}

func TestNativeProvisioner_VerifyAppliedASC_FailsFastOnMissingASC_BUG07(t *testing.T) {
	t.Parallel()
	l := logger.NewDiscard()
	base := rcitest.NewMockClient()
	var deleted []string
	base.DeleteInterfaceFunc = func(_ context.Context, name string) error {
		deleted = append(deleted, name)
		return nil
	}
	client := &mockConfigReaderClient{
		MockClient: base,
		rcCfg:      &rci.RunningInterfaceConfig{Wireguard: &rci.WGConfig{ASC: nil}},
	}
	p := NewNativeProvisioner("default", client, netstacktest.NewMockManager(), l)
	p.SetConfig(&parsers.TransportConfig{
		Protocol: parsers.ProtoAWG,
		Endpoint: "198.51.100.10:443",
		Auth:     map[string]string{"PublicKey": "pubkey"},
		Obfs:     map[string]any{"HeaderProtectionKey": "dGVzdC1ocGsta2V5LWF3ZzMxLW1vZGVhLTAwMDAwMDA="},
	})

	if err := p.Start(context.Background()); err == nil {
		t.Fatal("expected fail-fast error when RCI dropped wireguard.asc")
	}
	if len(deleted) != 1 || deleted[0] != "Wireguard0" {
		t.Fatalf("expected rolled-back interface deletion, got %v", deleted)
	}

	// Succeeds when RCI persisted HeaderProtectionKey in wireguard.asc.
	deleted = nil
	client.rcCfg = &rci.RunningInterfaceConfig{
		Wireguard: &rci.WGConfig{
			ASC: &rci.WGObfuscation{HeaderProtectionKey: "dGVzdC1ocGsta2V5LWF3ZzMxLW1vZGVhLTAwMDAwMDA="},
		},
	}
	if err := p.Start(context.Background()); err != nil {
		t.Fatalf("expected Start to succeed when wireguard.asc persisted, got: %v", err)
	}
}

func TestNativeProvisioner_ProbeHandshakeAndCleanPeerRecreate_A1(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	base := rcitest.NewMockClient()
	var deleted []string
	var snapshot []rci.InterfaceStatus
	base.GetInterfacesFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
		return []rci.InterfaceStatus{
			{ID: "Wireguard1", Type: TypeWireguard, Index: 1, Description: AmnisVPNDescription + ":default"},
		}, nil
	}
	base.GetInterfaceSnapshotFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
		return snapshot, nil
	}
	base.DeleteInterfaceFunc = func(_ context.Context, name string) error {
		deleted = append(deleted, name)
		return nil
	}
	stack := netstacktest.NewMockManager()
	p := NewNativeProvisioner("default", base, stack, logger.NewDiscard())
	p.nowFn = func() time.Time { return now }

	primary := &parsers.TransportConfig{
		Protocol: parsers.ProtoAWG,
		Endpoint: "198.51.100.1:443",
		Auth:     map[string]string{"PublicKey": "primary-key"},
	}
	p.SetConfig(primary)
	if err := p.Start(context.Background()); err != nil {
		t.Fatalf("Start(primary): %v", err)
	}

	// Connected interface with fresh peer handshake -> healthy + HasLiveHandshake()==true.
	snapshot = []rci.InterfaceStatus{{
		ID: "Wireguard1", Type: TypeWireguard, Index: 1, Connected: flex.Bool(true),
		Wireguard: &rci.WGStatus{Peer: []rci.WGPeerStatus{{LastHandshake: 15, Online: flex.Bool(true)}}},
	}}
	if err := p.Probe(context.Background()); err != nil {
		t.Fatalf("expected healthy Probe, got: %v", err)
	}
	if !p.HasLiveHandshake() {
		t.Fatal("expected HasLiveHandshake() == true after fresh RCI handshake")
	}

	// Connected interface whose peer handshake went stale (>4m) -> MUST fail with ErrStaleHandshake.
	snapshot[0].Wireguard.Peer[0].LastHandshake = 310
	snapshot[0].Wireguard.Peer[0].Online = flex.Bool(false)
	err := p.Probe(context.Background())
	if !errors.Is(err, vpn.ErrStaleHandshake) {
		t.Fatalf("expected ErrStaleHandshake on stale native peer, got: %v", err)
	}
	if p.HasLiveHandshake() {
		t.Fatal("expected HasLiveHandshake() == false on stale native peer")
	}

	// Switching to backup profile with a different PublicKey MUST delete Wireguard1 before EnsureInterface.
	backup := &parsers.TransportConfig{
		Protocol: parsers.ProtoAWG,
		Endpoint: "203.0.113.2:443",
		Auth:     map[string]string{"PublicKey": "backup-key"},
	}
	p.SetConfig(backup)
	if err := p.Start(context.Background()); err != nil {
		t.Fatalf("Start(backup): %v", err)
	}
	if len(deleted) != 1 || deleted[0] != "Wireguard1" {
		t.Fatalf("expected Wireguard1 deleted before switching peer key, got deleted=%v", deleted)
	}
}
