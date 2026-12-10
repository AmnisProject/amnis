// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package netstacktest provides test-only mocks for internal/platform/netstack.
// Kept outside internal/platform/netstack so zero mock bytes enter production binaries.
package netstacktest

import (
	"context"
	"fmt"
	"sync"

	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

// MockManager provides a complete network stack simulation for unit tests.
type MockManager struct {
	IPSetMock           *MockIPSet
	PBRMock             *MockPBR
	NetMock             *MockNetwork
	FirewallMock        *MockFirewall
	WaitInterfaceCalled map[string]int
}

// NewMockManager initializes a clean mock instance with all backends ready.
func NewMockManager() *MockManager {
	return &MockManager{
		IPSetMock:           &MockIPSet{Entries: make(map[string][]string)},
		PBRMock:             &MockPBR{},
		NetMock:             &MockNetwork{},
		FirewallMock:        &MockFirewall{},
		WaitInterfaceCalled: make(map[string]int),
	}
}

func (m *MockManager) IPSet() netstack.IPSetManager       { return m.IPSetMock }
func (m *MockManager) PBR() netstack.PBRManager           { return m.PBRMock }
func (m *MockManager) Network() netstack.NetworkManager   { return m.NetMock }
func (m *MockManager) Firewall() netstack.FirewallManager { return m.FirewallMock }

// MockFirewall simulates iptables/mangle operations.
type MockFirewall struct {
	mu           sync.Mutex
	AnchorBridge string
	AppliedRules []string
	DeviceRules  []netstack.DeviceRule
	SubnetRules  []netstack.SubnetRule
	Cleanups     int
	ApplyErr     error
}

func (m *MockFirewall) SetAnchorBridge(bridge string) {
	m.mu.Lock()
	m.AnchorBridge = bridge
	m.mu.Unlock()
}

func (m *MockFirewall) ApplyMangleRules(_ context.Context, mark uint32, ipsetName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ApplyErr != nil {
		return m.ApplyErr
	}
	m.AppliedRules = append(m.AppliedRules, fmt.Sprintf("mark:0x%x,set:%s", mark, ipsetName))
	return nil
}

func (m *MockFirewall) ApplyDeviceRules(_ context.Context, _ netstack.IPSetManager, rules []netstack.DeviceRule) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ApplyErr != nil {
		return "", m.ApplyErr
	}
	m.DeviceRules = append([]netstack.DeviceRule(nil), rules...)
	return netstack.BackendXTMac, nil
}

func (m *MockFirewall) SyncDeviceAccounting(_ context.Context, _ string, _ []string) error {
	return nil
}

func (m *MockFirewall) ReadDeviceAccounting(_ context.Context) (map[string]netstack.DeviceTraffic, error) {
	return map[string]netstack.DeviceTraffic{}, nil
}

func (m *MockFirewall) SetBlockQUIC(_ context.Context, _ bool) error {
	return nil
}

func (m *MockFirewall) EnableMasquerade(_ context.Context, outIface string) error {
	m.mu.Lock()
	m.AppliedRules = append(m.AppliedRules, "masq:"+outIface)
	m.mu.Unlock()
	return nil
}

func (m *MockFirewall) Cleanup(_ context.Context) error {
	m.mu.Lock()
	m.Cleanups++
	m.mu.Unlock()
	return nil
}

// MockIPSet simulates Linux IPSet table operations.
type MockIPSet struct {
	mu      sync.RWMutex
	Sets    map[string]string
	Entries map[string][]string
}

func (m *MockIPSet) Create(_ context.Context, name, stype string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Sets == nil {
		m.Sets = make(map[string]string)
	}
	m.Sets[name] = stype
	return nil
}

func (m *MockIPSet) Destroy(_ context.Context, _ string) error { return nil }

func (m *MockIPSet) Add(_ context.Context, name, entry string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Entries[name] = append(m.Entries[name], entry)
	return nil
}

func (m *MockIPSet) Delete(_ context.Context, _, _ string) error { return nil }

func (m *MockIPSet) AddBatch(_ context.Context, name string, entries []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Entries[name] = append(m.Entries[name], entries...)
	return nil
}

func (m *MockIPSet) Flush(_ context.Context, _ string) error { return nil }

func (m *MockIPSet) List(_ context.Context, name string) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]string(nil), m.Entries[name]...), nil
}

func (m *MockIPSet) Exists(_ context.Context, _ string) (bool, error) { return true, nil }

// MockPBR simulates Ironclad PBR orchestration.
type MockPBR struct {
	mu       sync.Mutex
	Applied  []netstack.PBRConfig
	Cleanups int
}

func (m *MockPBR) Apply(_ context.Context, cfg netstack.PBRConfig) error {
	m.mu.Lock()
	m.Applied = append(m.Applied, cfg)
	m.mu.Unlock()
	return nil
}

func (m *MockPBR) Cleanup(_ context.Context) error {
	m.mu.Lock()
	m.Cleanups++
	m.mu.Unlock()
	return nil
}

func (m *MockPBR) Status(_ context.Context) (netstack.PBRStatus, error) {
	return netstack.PBRStatus{IsActive: true}, nil
}

// MockNetwork simulates low-level kernel networking operations.
type MockNetwork struct {
	mu              sync.Mutex
	DisabledIPv6    map[string]bool
	ConfiguredIface map[string]string
	Rules           []netstack.RuleConfig
	Routes          []netstack.RouteConfig
	WaitFunc        func(ctx context.Context, name string) error
	AddRuleFunc     func(cfg netstack.RuleConfig) error
	AddRouteFunc    func(cfg netstack.RouteConfig) error
}

func (m *MockNetwork) ConfigureInterface(name, cidr string, mtu int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ConfiguredIface == nil {
		m.ConfiguredIface = make(map[string]string)
	}
	m.ConfiguredIface[name] = fmt.Sprintf("%s@%d", cidr, mtu)
	return nil
}

func (m *MockNetwork) AddRule(cfg netstack.RuleConfig) error {
	if m.AddRuleFunc != nil {
		return m.AddRuleFunc(cfg)
	}
	m.mu.Lock()
	m.Rules = append(m.Rules, cfg)
	m.mu.Unlock()
	return nil
}

func (m *MockNetwork) DeleteRule(cfg netstack.RuleConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.Rules[:0]
	for _, r := range m.Rules {
		if r.Table == cfg.Table && r.Mark == cfg.Mark && r.Priority == cfg.Priority {
			continue
		}
		kept = append(kept, r)
	}
	m.Rules = kept
	return nil
}

func (m *MockNetwork) AddRoute(cfg netstack.RouteConfig) error {
	if m.AddRouteFunc != nil {
		return m.AddRouteFunc(cfg)
	}
	m.mu.Lock()
	m.Routes = append(m.Routes, cfg)
	m.mu.Unlock()
	return nil
}

func (m *MockNetwork) DeleteRoute(_ netstack.RouteConfig) error { return nil }

func (m *MockNetwork) ListRules() ([]netstack.RuleConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]netstack.RuleConfig(nil), m.Rules...), nil
}

func (m *MockNetwork) WaitInterface(ctx context.Context, name string) error {
	if m.WaitFunc != nil {
		return m.WaitFunc(ctx, name)
	}
	return nil
}

func (m *MockNetwork) DisableIPv6(iface string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.DisabledIPv6 == nil {
		m.DisabledIPv6 = make(map[string]bool)
	}
	m.DisabledIPv6[iface] = true
	return nil
}
