// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

// InterfaceRegistry maintains a thread-safe semantic snapshot of router interfaces.
type InterfaceRegistry struct {
	mu     sync.RWMutex
	client KeeneticClient
	ifaces map[string]InterfaceStatus
}

// NewInterfaceRegistry creates a new thread-safe registry instance.
func NewInterfaceRegistry(client KeeneticClient) *InterfaceRegistry {
	return &InterfaceRegistry{
		client: client,
		ifaces: make(map[string]InterfaceStatus),
	}
}

// Refresh fetches a detailed snapshot from the router and atomically swaps the registry map.
func (r *InterfaceRegistry) Refresh(ctx context.Context) error {
	snapshot, err := r.client.GetInterfaceSnapshot(ctx)
	if err != nil {
		return fmt.Errorf("registry: failed to refresh snapshot: %w", err)
	}

	newMap := make(map[string]InterfaceStatus, len(snapshot))
	for i := range snapshot {
		newMap[snapshot[i].ID] = snapshot[i]
	}

	r.mu.Lock()
	r.ifaces = newMap
	r.mu.Unlock()
	return nil
}

// All returns all discovered interfaces.
func (r *InterfaceRegistry) All() []InterfaceStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()

	res := make([]InterfaceStatus, 0, len(r.ifaces))
	for k := range r.ifaces {
		res = append(res, r.ifaces[k])
	}
	return res
}

// FindByTrait returns interfaces possessing a specific trait (e.g., "Wireguard").
func (r *InterfaceRegistry) FindByTrait(trait string) []InterfaceStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var res []InterfaceStatus
	for k := range r.ifaces {
		iface := r.ifaces[k]
		for _, t := range iface.Traits {
			if strings.EqualFold(t, trait) {
				res = append(res, iface)
				break
			}
		}
	}
	return res
}

// GetWANs returns all active interfaces marked as Global (Internet-facing).
func (r *InterfaceRegistry) GetWANs() []InterfaceStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var res []InterfaceStatus
	for k := range r.ifaces {
		iface := r.ifaces[k]
		if iface.Global.Value() && iface.Connected.Value() {
			res = append(res, iface)
		}
	}
	return res
}
