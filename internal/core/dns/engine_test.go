// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"context"
	"net"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
	"golang.org/x/net/dns/dnsmessage"
)

func startMockUDPUpstream(t *testing.T, replyIP [4]byte) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start mock UDP upstream: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })

	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, rerr := pc.ReadFrom(buf)
			if rerr != nil {
				return
			}
			var p dnsmessage.Parser
			h, _ := p.Start(buf[:n])
			q, _ := p.Question()

			resp := dnsmessage.Message{
				Header:    dnsmessage.Header{ID: h.ID, Response: true},
				Questions: []dnsmessage.Question{q},
				Answers: []dnsmessage.Resource{
					{
						Header: dnsmessage.ResourceHeader{
							Name:  q.Name,
							Type:  dnsmessage.TypeA,
							Class: dnsmessage.ClassINET,
							TTL:   60,
						},
						Body: &dnsmessage.AResource{A: replyIP},
					},
				},
			}
			packed, _ := resp.Pack()
			_, _ = pc.WriteTo(packed, addr)
		}
	}()
	return pc.LocalAddr().String()
}

func TestDNSBridge_HandlePacket_Industrial(t *testing.T) {
	l := logger.NewDiscard()
	engine := ulm.NewRadixEngine(nil)
	engine.Add("blocked.com", ulm.RouteDefault)
	engine.Add("direct.local", ulm.RouteBypass)
	resolver := &mockResolver{engine: engine}
	upstreamAddr := startMockUDPUpstream(t, [4]byte{198, 51, 100, 10})

	t.Run("Match and Synchronous Inject", func(t *testing.T) {
		mStack := netstacktest.NewMockManager()
		bridge := NewAmnisDNSBridge(resolver, mStack.IPSet(), l)
		bridge.SetUpstreamAddr(upstreamAddr)
		lc, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
		defer func() { _ = lc.Close() }()

		query := dnsmessage.Message{
			Header: dnsmessage.Header{ID: 1234, RecursionDesired: true},
			Questions: []dnsmessage.Question{
				{Name: dnsmessage.MustNewName("blocked.com."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
			},
		}
		raw, _ := query.Pack()
		clientAddr := &net.UDPAddr{IP: net.ParseIP("192.168.1.100"), Port: 12345}

		var upConn *net.UDPConn
		var upAddr string
		respBuf := make([]byte, 4096)
		bridge.handleUDPPacket(lc, raw, respBuf, clientAddr, &upConn, &upAddr)
		if upConn != nil {
			defer func() { _ = upConn.Close() }()
		}

		ips, _ := mStack.IPSet().List(context.Background(), "amnis_unlock")
		if len(ips) != 1 || ips[0] != "198.51.100.10" {
			t.Errorf("expected 198.51.100.10 injected for blocked.com, got %v", ips)
		}
	})

	t.Run("Bypass Route Does Not Inject", func(t *testing.T) {
		mStack := netstacktest.NewMockManager()
		bridge := NewAmnisDNSBridge(resolver, mStack.IPSet(), l)
		bridge.SetUpstreamAddr(upstreamAddr)
		lc, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
		defer func() { _ = lc.Close() }()

		query := dnsmessage.Message{
			Header: dnsmessage.Header{ID: 5555},
			Questions: []dnsmessage.Question{
				{Name: dnsmessage.MustNewName("direct.local."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
			},
		}
		raw, _ := query.Pack()
		clientAddr := &net.UDPAddr{IP: net.ParseIP("192.168.1.101"), Port: 12346}

		var upConn *net.UDPConn
		var upAddr string
		respBuf := make([]byte, 4096)
		bridge.handleUDPPacket(lc, raw, respBuf, clientAddr, &upConn, &upAddr)
		if upConn != nil {
			defer func() { _ = upConn.Close() }()
		}

		ips, _ := mStack.IPSet().List(context.Background(), "amnis_unlock")
		if len(ips) > 0 {
			t.Errorf("expected no injection for bypass domain, got %v", ips)
		}
	})

	t.Run("Malformed Packet Handling", func(t *testing.T) {
		mStack := netstacktest.NewMockManager()
		bridge := NewAmnisDNSBridge(resolver, mStack.IPSet(), l)
		lc, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
		defer func() { _ = lc.Close() }()

		var upConn *net.UDPConn
		var upAddr string
		bridge.handleUDPPacket(lc, []byte{0, 1, 2, 3}, make([]byte, 4096), &net.UDPAddr{IP: net.ParseIP("192.168.1.102"), Port: 12347}, &upConn, &upAddr)
	})

	t.Run("Start Port Collision", func(t *testing.T) {
		mStack := netstacktest.NewMockManager()
		ln, lerr := net.ListenPacket("udp", "127.0.0.1:0")
		if lerr != nil {
			t.Skip("could not occupy port for test")
		}
		defer func() { _ = ln.Close() }()

		bridge := NewAmnisDNSBridge(resolver, mStack.IPSet(), l)
		bridge.SetListenPort(ln.LocalAddr().(*net.UDPAddr).Port)
		if err := bridge.Start(context.Background()); err == nil {
			_ = bridge.Stop(context.Background())
			t.Error("expected error when starting on occupied port")
		}
	})

	t.Run("Suppress AAAA When DisableIPv6 Enabled", func(t *testing.T) {
		mStack := netstacktest.NewMockManager()
		bridge := NewAmnisDNSBridge(resolver, mStack.IPSet(), l)
		bridge.SetDisableIPv6(true)

		serverConn, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
		defer func() { _ = serverConn.Close() }()

		clientConn, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
		defer func() { _ = clientConn.Close() }()

		query := dnsmessage.Message{
			Header: dnsmessage.Header{ID: 4321, RecursionDesired: true},
			Questions: []dnsmessage.Question{
				{Name: dnsmessage.MustNewName("blocked.com."), Type: dnsmessage.TypeAAAA, Class: dnsmessage.ClassINET},
			},
		}
		raw, _ := query.Pack()
		var upConn *net.UDPConn
		var upAddr string
		bridge.handleUDPPacket(serverConn, raw, make([]byte, 4096), clientConn.LocalAddr().(*net.UDPAddr), &upConn, &upAddr)

		got := make([]byte, 512)
		n, _, rerr := clientConn.ReadFromUDP(got)
		if rerr != nil {
			t.Fatalf("failed to read AAAA response: %v", rerr)
		}
		var msg dnsmessage.Message
		if uerr := msg.Unpack(got[:n]); uerr != nil {
			t.Fatalf("unpack failed: %v", uerr)
		}
		if len(msg.Answers) != 0 {
			t.Fatalf("expected 0 answers for suppressed AAAA query, got %d", len(msg.Answers))
		}
	})

	t.Run("Idempotent Stop and Restart", func(t *testing.T) {
		mStack := netstacktest.NewMockManager()
		bridge := NewAmnisDNSBridge(resolver, mStack.IPSet(), l)
		bridge.SetListenPort(0)
		bridge.SetUpstreamAddr(upstreamAddr)

		if err := bridge.Start(context.Background()); err != nil {
			t.Fatalf("Start failed: %v", err)
		}
		if err := bridge.Stop(context.Background()); err != nil {
			t.Fatalf("first Stop failed: %v", err)
		}
		if err := bridge.Stop(context.Background()); err != nil {
			t.Fatalf("second Stop failed: %v", err)
		}
	})
}

func TestDNSBridge_TCPProxyAndInject(t *testing.T) {
	l := logger.NewDiscard()
	stack := netstacktest.NewMockManager()
	engine := ulm.NewRadixEngine(nil)
	engine.Add("tcp-blocked.example", ulm.RouteDefault)
	resolver := &mockResolver{engine: engine}

	// Start mock TCP DNS upstream.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock tcp upstream: %v", err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			go func(conn net.Conn) {
				defer func() { _ = conn.Close() }()
				req, rerr := readTCPDNSFrame(conn)
				if rerr != nil {
					return
				}
				var p dnsmessage.Parser
				h, _ := p.Start(req)
				q, _ := p.Question()
				resp := dnsmessage.Message{
					Header:    dnsmessage.Header{ID: h.ID, Response: true},
					Questions: []dnsmessage.Question{q},
					Answers: []dnsmessage.Resource{
						{
							Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60},
							Body:   &dnsmessage.AResource{A: [4]byte{203, 0, 113, 77}},
						},
					},
				}
				packed, _ := resp.Pack()
				_ = writeTCPDNSFrame(conn, packed)
			}(c)
		}
	}()

	bridge := NewAmnisDNSBridge(resolver, stack.IPSet(), l)
	bridge.SetListenPort(0)
	bridge.SetUpstreamAddr(ln.Addr().String())
	if serr := bridge.Start(context.Background()); serr != nil {
		t.Fatalf("Start bridge: %v", serr)
	}
	defer func() { _ = bridge.Stop(context.Background()) }()

	query := dnsmessage.Message{
		Header: dnsmessage.Header{ID: 7777, RecursionDesired: true},
		Questions: []dnsmessage.Question{
			{Name: dnsmessage.MustNewName("tcp-blocked.example."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
		},
	}
	raw, _ := query.Pack()

	resp, err := exchangeTCP(bridge.ListenAddr(), raw, 7777)
	if err != nil {
		t.Fatalf("TCP DNS query through bridge failed: %v", err)
	}
	if len(resp) == 0 {
		t.Fatal("empty TCP DNS response")
	}

	ips, _ := stack.IPSet().List(context.Background(), "amnis_unlock")
	if len(ips) != 1 || ips[0] != "203.0.113.77" {
		t.Errorf("expected 203.0.113.77 injected from TCP DNS response, got %v", ips)
	}
}
