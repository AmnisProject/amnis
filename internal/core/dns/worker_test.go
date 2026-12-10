// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
	"golang.org/x/net/dns/dnsmessage"
)

func TestDNSBridge_Worker_Industrial(t *testing.T) {
	l := logger.NewDiscard()
	stack := netstacktest.NewMockManager()
	engine := ulm.NewRadixEngine(nil)
	engine.Add("test.worker", ulm.RouteDefault)
	resolver := &mockResolver{engine: engine}

	upstreamAddr := startMockUDPUpstream(t, [4]byte{192, 0, 2, 42})

	bridge := NewAmnisDNSBridge(resolver, stack.IPSet(), l)
	bridge.SetListenPort(0)
	bridge.SetUpstreamAddr(upstreamAddr)

	if err := bridge.Start(context.Background()); err != nil {
		t.Fatalf("failed to start bridge: %v", err)
	}
	defer func() { _ = bridge.Stop(context.Background()) }()

	client, err := net.Dial("udp", bridge.ListenAddr())
	if err != nil {
		t.Fatalf("failed to dial bridge: %v", err)
	}
	defer func() { _ = client.Close() }()
	_ = client.SetDeadline(time.Now().Add(2 * time.Second))

	query := dnsmessage.Message{
		Header: dnsmessage.Header{ID: 9999},
		Questions: []dnsmessage.Question{
			{Name: dnsmessage.MustNewName("test.worker."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
		},
	}
	raw, _ := query.Pack()
	if _, err := client.Write(raw); err != nil {
		t.Fatalf("write to bridge: %v", err)
	}

	reply := make([]byte, 512)
	if _, err := client.Read(reply); err != nil {
		t.Fatalf("read reply from bridge: %v", err)
	}

	ips, _ := stack.IPSet().List(context.Background(), "amnis_unlock")
	if len(ips) != 1 || ips[0] != "192.0.2.42" {
		t.Errorf("expected 192.0.2.42 injected synchronously before reply, got %v", ips)
	}
}
