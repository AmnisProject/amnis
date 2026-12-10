// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"context"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
	"golang.org/x/net/dns/dnsmessage"
)

type mockResolver struct {
	engine ulm.Engine
}

func (m *mockResolver) GetActiveEngine() ulm.Engine { return m.engine }

func TestDNSBridge_ProcessResponse_Industrial(t *testing.T) {
	l := logger.NewDiscard()
	stack := netstacktest.NewMockManager()
	bridge := NewAmnisDNSBridge(&mockResolver{}, stack.IPSet(), l)

	t.Run("Extract A Records and Inject Synchronously", func(t *testing.T) {
		msg := dnsmessage.Message{
			Header: dnsmessage.Header{Response: true},
			Answers: []dnsmessage.Resource{
				{
					Header: dnsmessage.ResourceHeader{
						Name:  dnsmessage.MustNewName("amnis.project."),
						Type:  dnsmessage.TypeA,
						Class: dnsmessage.ClassINET,
					},
					Body: &dnsmessage.AResource{A: [4]byte{1, 2, 3, 4}},
				},
			},
		}
		raw, _ := msg.Pack()

		bridge.processResponse(context.Background(), raw, "amnis.project", ulm.RouteDefault)

		ips, _ := stack.IPSet().List(context.Background(), "amnis_unlock")
		if len(ips) != 1 || ips[0] != "1.2.3.4" {
			t.Errorf("expected IPSet injection of 1.2.3.4, got %v", ips)
		}

		bridge.processResponse(context.Background(), raw, "corp.internal", ulm.RouteID(2))
		ips2, _ := stack.IPSet().List(context.Background(), "amnis_unlock_2")
		if len(ips2) != 1 || ips2[0] != "1.2.3.4" {
			t.Errorf("expected route 2 IPSet injection into amnis_unlock_2, got %v", ips2)
		}

		// Poisoned private/loopback A records must never be injected into VPN IPSet.
		poison := dnsmessage.Message{
			Header: dnsmessage.Header{Response: true},
			Answers: []dnsmessage.Resource{
				{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("evil.test."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}, Body: &dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}}},
				{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("evil.test."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}, Body: &dnsmessage.AResource{A: [4]byte{192, 168, 1, 1}}},
			},
		}
		pRaw, _ := poison.Pack()
		if injected := bridge.processResponse(context.Background(), pRaw, "evil.test", ulm.RouteDefault); len(injected) != 0 {
			t.Errorf("expected 0 injected IPs for loopback/RFC1918 reply, got %v", injected)
		}
	})
}
