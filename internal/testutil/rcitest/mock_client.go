// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package rcitest provides test-only programmable mocks for internal/platform/rci.
// Kept outside internal/platform/rci so zero mock bytes enter production binaries.
package rcitest

import (
	"context"
	"sync"

	"github.com/AmnisProject/amnis/internal/platform/rci"
)

// MockClient is a thread-safe programmable mock implementing rci.KeeneticClient.
type MockClient struct {
	mu sync.RWMutex

	GetVersionFunc                func(ctx context.Context) (*rci.ShowVersionResponse, error)
	GetInterfacesFunc             func(ctx context.Context) ([]rci.InterfaceStatus, error)
	GetInterfaceSnapshotFunc      func(ctx context.Context) ([]rci.InterfaceStatus, error)
	GetPoliciesFunc               func(ctx context.Context) ([]rci.IPPolicyStatus, error)
	GetHotspotDevicesFunc         func(ctx context.Context) ([]rci.HotspotDevice, error)
	EnsureInterfaceFunc           func(ctx context.Context, cfg rci.InterfaceConfig) error
	DeleteInterfaceFunc           func(ctx context.Context, id string) error
	ProvisionSplitWiFiSegmentFunc func(ctx context.Context, cfg rci.SplitWiFiConfig) (string, error)
	ConfigureDoHFunc              func(ctx context.Context, urls []string) error
	SetDNSOverrideFunc            func(ctx context.Context, enabled bool) error
	SetIPv6StateFunc              func(ctx context.Context, enabled bool) error
	DisableIPv6Func               func(ctx context.Context, iface string) error
	MuteInterfaceDNSFunc          func(ctx context.Context, id string) error
	RestoreInterfaceDNSFunc       func(ctx context.Context, iface string, servers []string) error
	ExecuteRawFunc                func(ctx context.Context, command string) (string, error)
	SaveFunc                      func(ctx context.Context) error

	Calls            map[string]int
	LastInterfaceCfg rci.InterfaceConfig
	LastCommand      string
}

// NewMockClient initializes a clean mock instance.
func NewMockClient() *MockClient {
	return &MockClient{Calls: make(map[string]int)}
}

func (m *MockClient) inc(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Calls == nil {
		m.Calls = make(map[string]int)
	}
	m.Calls[name]++
}

func (m *MockClient) GetVersion(ctx context.Context) (*rci.ShowVersionResponse, error) {
	m.inc("GetVersion")
	if m.GetVersionFunc != nil {
		return m.GetVersionFunc(ctx)
	}
	return &rci.ShowVersionResponse{}, nil
}

func (m *MockClient) GetInterfaces(ctx context.Context) ([]rci.InterfaceStatus, error) {
	m.inc("GetInterfaces")
	if m.GetInterfacesFunc != nil {
		return m.GetInterfacesFunc(ctx)
	}
	return nil, nil
}

func (m *MockClient) GetInterfaceSnapshot(ctx context.Context) ([]rci.InterfaceStatus, error) {
	m.inc("GetInterfaceSnapshot")
	if m.GetInterfaceSnapshotFunc != nil {
		return m.GetInterfaceSnapshotFunc(ctx)
	}
	return nil, nil
}

func (m *MockClient) GetPolicies(ctx context.Context) ([]rci.IPPolicyStatus, error) {
	m.inc("GetPolicies")
	if m.GetPoliciesFunc != nil {
		return m.GetPoliciesFunc(ctx)
	}
	return nil, nil
}

func (m *MockClient) GetHotspotDevices(ctx context.Context) ([]rci.HotspotDevice, error) {
	m.inc("GetHotspotDevices")
	if m.GetHotspotDevicesFunc != nil {
		return m.GetHotspotDevicesFunc(ctx)
	}
	return nil, nil
}

func (m *MockClient) EnsureInterface(ctx context.Context, cfg rci.InterfaceConfig) error {
	m.inc("EnsureInterface")
	m.mu.Lock()
	m.LastInterfaceCfg = cfg
	m.mu.Unlock()
	if m.EnsureInterfaceFunc != nil {
		return m.EnsureInterfaceFunc(ctx, cfg)
	}
	return nil
}

func (m *MockClient) DeleteInterface(ctx context.Context, id string) error {
	m.inc("DeleteInterface")
	if m.DeleteInterfaceFunc != nil {
		return m.DeleteInterfaceFunc(ctx, id)
	}
	return nil
}

func (m *MockClient) ProvisionSplitWiFiSegment(ctx context.Context, cfg rci.SplitWiFiConfig) (string, error) {
	m.inc("ProvisionSplitWiFiSegment")
	if m.ProvisionSplitWiFiSegmentFunc != nil {
		return m.ProvisionSplitWiFiSegmentFunc(ctx, cfg)
	}
	if cfg.BridgeID != "" {
		return cfg.BridgeID, nil
	}
	return "Bridge2", nil
}

func (m *MockClient) ConfigureDoH(ctx context.Context, urls []string) error {
	m.inc("ConfigureDoH")
	if m.ConfigureDoHFunc != nil {
		return m.ConfigureDoHFunc(ctx, urls)
	}
	return nil
}

func (m *MockClient) SetDNSOverride(ctx context.Context, enabled bool) error {
	m.inc("SetDNSOverride")
	if m.SetDNSOverrideFunc != nil {
		return m.SetDNSOverrideFunc(ctx, enabled)
	}
	return nil
}

func (m *MockClient) SetIPv6State(ctx context.Context, enabled bool) error {
	m.inc("SetIPv6State")
	if m.SetIPv6StateFunc != nil {
		return m.SetIPv6StateFunc(ctx, enabled)
	}
	return nil
}

func (m *MockClient) DisableIPv6(ctx context.Context, iface string) error {
	m.inc("DisableIPv6")
	if m.DisableIPv6Func != nil {
		return m.DisableIPv6Func(ctx, iface)
	}
	return nil
}

func (m *MockClient) MuteInterfaceDNS(ctx context.Context, id string) error {
	m.inc("MuteInterfaceDNS")
	if m.MuteInterfaceDNSFunc != nil {
		return m.MuteInterfaceDNSFunc(ctx, id)
	}
	return nil
}

func (m *MockClient) RestoreInterfaceDNS(ctx context.Context, iface string, servers []string) error {
	m.inc("RestoreInterfaceDNS")
	if m.RestoreInterfaceDNSFunc != nil {
		return m.RestoreInterfaceDNSFunc(ctx, iface, servers)
	}
	return nil
}

func (m *MockClient) ExecuteRaw(ctx context.Context, cmd string) (string, error) {
	m.inc("ExecuteRaw")
	m.mu.Lock()
	m.LastCommand = cmd
	m.mu.Unlock()
	if m.ExecuteRawFunc != nil {
		return m.ExecuteRawFunc(ctx, cmd)
	}
	return "", nil
}

func (m *MockClient) Save(ctx context.Context) error {
	m.inc("Save")
	if m.SaveFunc != nil {
		return m.SaveFunc(ctx)
	}
	return nil
}
