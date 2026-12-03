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

		bridge.processResponse(raw, "amnis.project", ulm.RouteDefault)

		ips, _ := stack.IPSet().List(context.Background(), "amnis_unlock")
		if len(ips) != 1 || ips[0] != "1.2.3.4" {
			t.Errorf("expected IPSet injection of 1.2.3.4, got %v", ips)
		}

		bridge.processResponse(raw, "corp.internal", ulm.RouteID(2))
		ips2, _ := stack.IPSet().List(context.Background(), "amnis_unlock_2")
		if len(ips2) != 1 || ips2[0] != "1.2.3.4" {
			t.Errorf("expected route 2 IPSet injection into amnis_unlock_2, got %v", ips2)
		}
	})
}
