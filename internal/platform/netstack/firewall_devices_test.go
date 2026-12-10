// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

type stubDeviceIPSet struct {
	sets    map[string]string
	entries map[string][]string
}

func (s *stubDeviceIPSet) Create(_ context.Context, name, setType string) error {
	if s.sets == nil {
		s.sets = make(map[string]string)
	}
	s.sets[name] = setType
	return nil
}
func (s *stubDeviceIPSet) Destroy(_ context.Context, _ string) error { return nil }
func (s *stubDeviceIPSet) Add(_ context.Context, name, entry string) error {
	if s.entries == nil {
		s.entries = make(map[string][]string)
	}
	s.entries[name] = append(s.entries[name], entry)
	return nil
}
func (s *stubDeviceIPSet) Delete(_ context.Context, _, _ string) error { return nil }
func (s *stubDeviceIPSet) AddBatch(_ context.Context, name string, entries []string) error {
	if s.entries == nil {
		s.entries = make(map[string][]string)
	}
	s.entries[name] = append(s.entries[name], entries...)
	return nil
}

func (s *stubDeviceIPSet) Flush(_ context.Context, name string) error {
	if s.entries != nil {
		delete(s.entries, name)
	}
	return nil
}

func (s *stubDeviceIPSet) List(_ context.Context, name string) ([]string, error) {
	return s.entries[name], nil
}

func (s *stubDeviceIPSet) Exists(_ context.Context, name string) (bool, error) {
	_, ok := s.sets[name]
	return ok, nil
}

func TestFirewallManager_ApplyDeviceRules_XTMac(t *testing.T) {
	t.Parallel()

	mc := &mockCommander{}
	mgr := &iptablesManager{
		log:           logger.NewDiscard(),
		exec:          mc,
		macMatchProbe: func(context.Context) bool { return true },
	}

	rules := []DeviceRule{
		{MAC: "aa:bb:cc:dd:ee:01", IP: "192.168.1.10", Mode: "full_vpn", RouteID: 2, Fwmark: 0x65},
		{MAC: "aa:bb:cc:dd:ee:02", IP: "192.168.1.11", Mode: "direct"},
	}

	backend, err := mgr.ApplyDeviceRules(context.Background(), nil, rules)
	if err != nil {
		t.Fatalf("ApplyDeviceRules() error = %v", err)
	}
	if backend != BackendXTMac {
		t.Fatalf("backend = %q, want %q", backend, BackendXTMac)
	}

	expected := []string{
		"-t mangle -N AMNIS_DEVICES",
		"-t mangle -F AMNIS_DEVICES",
		"-t mangle -A AMNIS_DEVICES -m mac --mac-source aa:bb:cc:dd:ee:02 -j ACCEPT",
		"-t mangle -A AMNIS_DEVICES -m mark --mark 0x0/0xff -m mac --mac-source aa:bb:cc:dd:ee:01 -j MARK --set-xmark 0x65/0xff",
	}
	if len(mc.calls) != len(expected) {
		t.Fatalf("got %d calls, want %d: %v", len(mc.calls), len(expected), mc.calls)
	}
	for i, want := range expected {
		if got := strings.Join(mc.calls[i], " "); got != want {
			t.Errorf("call %d:\n  want: %s\n  got:  %s", i, want, got)
		}
	}
}

func TestFirewallManager_ApplyDeviceRules_IPSetFallback(t *testing.T) {
	t.Parallel()

	mc := &mockCommander{}
	ipset := &stubDeviceIPSet{}
	mgr := &iptablesManager{
		log:           logger.NewDiscard(),
		exec:          mc,
		macMatchProbe: func(context.Context) bool { return false },
	}

	rules := []DeviceRule{
		{MAC: "aa:bb:cc:dd:ee:01", IP: "192.168.1.10", Mode: "full_vpn", RouteID: 1, Fwmark: 0x64},
		{MAC: "aa:bb:cc:dd:ee:02", IP: "192.168.1.11", Mode: "direct"},
	}

	backend, err := mgr.ApplyDeviceRules(context.Background(), ipset, rules)
	if err != nil {
		t.Fatalf("ApplyDeviceRules() error = %v", err)
	}
	if backend != BackendIPSet {
		t.Fatalf("backend = %q, want %q", backend, BackendIPSet)
	}
	if ipset.sets[devDirectIPSet] != "hash:ip" || ipset.sets[devFullIPSetBase] != "hash:ip" {
		t.Fatalf("expected hash:ip sets created, got %+v", ipset.sets)
	}
	if len(ipset.entries[devDirectIPSet]) != 1 || ipset.entries[devDirectIPSet][0] != "192.168.1.11" {
		t.Fatalf("unexpected direct ipset entries: %+v", ipset.entries)
	}
	if len(ipset.entries[devFullIPSetBase]) != 1 || ipset.entries[devFullIPSetBase][0] != "192.168.1.10" {
		t.Fatalf("unexpected full ipset entries: %+v", ipset.entries)
	}
}
