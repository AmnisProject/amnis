// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package supervisor

import "sync"

// Registry manages the ordered collection of registered payloads.
type Registry struct {
	mu       sync.RWMutex
	payloads []Payload
}

// NewRegistry initializes a new service registry.
func NewRegistry() *Registry {
	return &Registry{
		payloads: make([]Payload, 0),
	}
}

// Register adds a new payload to the registry.
func (r *Registry) Register(p Payload) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.payloads = append(r.payloads, p)
}

// All returns a shallow copy of all registered payloads.
func (r *Registry) All() []Payload {
	r.mu.RLock()
	defer r.mu.RUnlock()

	res := make([]Payload, len(r.payloads))
	copy(res, r.payloads)
	return res
}
