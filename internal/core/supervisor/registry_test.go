// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package supervisor

import (
	"context"
	"testing"
)

type mockPayload struct {
	id string
}

func (m *mockPayload) ID() string                     { return m.id }
func (m *mockPayload) Name() string                   { return "Mock Service" }
func (m *mockPayload) Status() ServiceStatus          { return StatusRunning }
func (m *mockPayload) IsCritical() bool               { return false }
func (m *mockPayload) PreStart(context.Context) error { return nil }
func (m *mockPayload) Start(context.Context) error    { return nil }
func (m *mockPayload) Stop(context.Context) error     { return nil }
func (m *mockPayload) Probe(context.Context) error    { return nil }

func TestRegistry_Industrial(t *testing.T) {
	reg := NewRegistry()

	t.Run("Basic Registration", func(t *testing.T) {
		reg.Register(&mockPayload{id: "vpn-1"})
		reg.Register(&mockPayload{id: "dns-1"})
		all := reg.All()
		if len(all) != 2 {
			t.Errorf("expected 2 registered services, got %d", len(all))
		}
	})

	t.Run("Thread Safety", func(t *testing.T) {
		const workers = 10
		done := make(chan bool, workers)
		for i := 0; i < workers; i++ {
			go func(id int) {
				reg.Register(&mockPayload{id: string(rune('a' + id))})
				_ = reg.All()
				done <- true
			}(i)
		}
		for i := 0; i < workers; i++ {
			<-done
		}
	})
}
