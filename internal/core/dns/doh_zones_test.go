// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"golang.org/x/net/dns/dnsmessage"
)

func buildTestDNSQuery(t *testing.T, id uint16, name string) []byte {
	t.Helper()
	msg := dnsmessage.Message{
		Header: dnsmessage.Header{ID: id, RecursionDesired: true},
		Questions: []dnsmessage.Question{{
			Name:  dnsmessage.MustNewName(name),
			Type:  dnsmessage.TypeA,
			Class: dnsmessage.ClassINET,
		}},
	}
	raw, err := msg.Pack()
	if err != nil {
		t.Fatalf("pack query: %v", err)
	}
	return raw
}

func buildTestDNSReply(t *testing.T, id uint16, name string, ip [4]byte) []byte {
	t.Helper()
	msg := dnsmessage.Message{
		Header: dnsmessage.Header{ID: id, Response: true, RecursionAvailable: true},
		Questions: []dnsmessage.Question{{
			Name:  dnsmessage.MustNewName(name),
			Type:  dnsmessage.TypeA,
			Class: dnsmessage.ClassINET,
		}},
		Answers: []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{
				Name:  dnsmessage.MustNewName(name),
				Type:  dnsmessage.TypeA,
				Class: dnsmessage.ClassINET,
				TTL:   60,
			},
			Body: &dnsmessage.AResource{A: ip},
		}},
	}
	raw, err := msg.Pack()
	if err != nil {
		t.Fatalf("pack reply: %v", err)
	}
	return raw
}

func TestSplitZoneRouterLongestSuffix(t *testing.T) {
	t.Parallel()
	r := NewSplitZoneRouter()
	r.Set([]config.SplitDNSZone{
		{Domain: "corp.local", Upstream: "10.50.0.53:53"},
		{Domain: "eu.corp.local", Upstream: "10.60.0.53:5353"},
		{Domain: "home.arpa", Upstream: "192.168.1.1"},
	})

	zone, up, ok := r.Resolve("db.eu.corp.local.")
	if !ok || zone != "eu.corp.local" || up != "10.60.0.53:5353" {
		t.Fatalf("longest suffix failed: ok=%v zone=%q up=%q", ok, zone, up)
	}
	zone, up, ok = r.Resolve("CORP.LOCAL")
	if !ok || zone != "corp.local" || up != "10.50.0.53:53" {
		t.Fatalf("exact match failed: ok=%v zone=%q up=%q", ok, zone, up)
	}
	if _, _, ok := r.Resolve("mycorp.local"); ok {
		t.Fatal("partial label suffix must not match")
	}
	if _, _, ok := r.Resolve("example.com"); ok {
		t.Fatal("public domain must not match split zones")
	}
}

func TestDoHClientRFC8484AndFailover(t *testing.T) {
	t.Parallel()

	var primaryHits atomic.Int32
	var backupHits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			primaryHits.Add(1)
			http.Error(w, "boom", http.StatusServiceUnavailable)
			return
		}
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != dohContentType {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		backupHits.Add(1)
		reqBody, _ := io.ReadAll(r.Body)
		reply := buildTestDNSReply(t, uint16(reqBody[0])<<8|uint16(reqBody[1]), "api.example.com.", [4]byte{198, 51, 100, 42})
		w.Header().Set("Content-Type", dohContentType)
		_, _ = w.Write(reply)
	}))
	defer srv.Close()

	cli := NewDoHClient([]config.DoHServer{
		{Name: "PrimaryDown", URL: srv.URL + "/fail"},
		{Name: "BackupOK", URL: srv.URL + "/dns-query"},
	}, srv.Client())

	q := buildTestDNSQuery(t, 0x1234, "api.example.com.")
	resp, label, err := cli.Exchange(context.Background(), q, 0x1234)
	if err != nil {
		t.Fatalf("DoH Exchange failed: %v", err)
	}
	if label != "doh:BackupOK" || len(resp) < 12 {
		t.Fatalf("unexpected DoH result: label=%q len=%d", label, len(resp))
	}
	if primaryHits.Load() != 1 || backupHits.Load() != 1 {
		t.Errorf("expected 1 primary hit and 1 backup hit, got primary=%d backup=%d", primaryHits.Load(), backupHits.Load())
	}

	// Subsequent query should stick to preferred BackupOK without retrying PrimaryDown first.
	q2 := buildTestDNSQuery(t, 0x5678, "api.example.com.")
	if _, label2, err := cli.Exchange(context.Background(), q2, 0x5678); err != nil || label2 != "doh:BackupOK" {
		t.Fatalf("second exchange failed: label=%q err=%v", label2, err)
	}
	if primaryHits.Load() != 1 || backupHits.Load() != 2 {
		t.Errorf("expected sticky preference on BackupOK, got primary=%d backup=%d", primaryHits.Load(), backupHits.Load())
	}
}

func TestDNSBridge_SplitZoneAndBuiltInDoH_UDP(t *testing.T) {
	t.Parallel()

	// Start a fake private zone UDP DNS server.
	zoneConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("listen zone udp: %v", err)
	}
	defer func() { _ = zoneConn.Close() }()

	go func() {
		buf := make([]byte, 1500)
		for {
			n, addr, rErr := zoneConn.ReadFromUDP(buf)
			if rErr != nil {
				return
			}
			if n >= 2 {
				id := uint16(buf[0])<<8 | uint16(buf[1])
				rep := buildTestDNSReply(t, id, "git.corp.local.", [4]byte{10, 50, 0, 10})
				_, _ = zoneConn.WriteToUDP(rep, addr)
			}
		}
	}()

	// Start a fake DoH TLS server for public queries.
	dohSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		id := uint16(body[0])<<8 | uint16(body[1])
		rep := buildTestDNSReply(t, id, "public.example.org.", [4]byte{203, 0, 113, 9})
		w.Header().Set("Content-Type", dohContentType)
		_, _ = w.Write(rep)
	}))
	defer dohSrv.Close()

	bridge := NewAmnisDNSBridge(nil, nil, logger.NewDiscard())
	bridge.SetListenPort(0)
	eventsCh := make(chan *QueryEvent, 8)
	bridge.SetEventSink(func(ev *QueryEvent) {
		eventsCh <- ev
	})
	bridge.SetSplitZones([]config.SplitDNSZone{
		{Domain: "corp.local", Upstream: zoneConn.LocalAddr().String()},
	})
	bridge.SetDoHClient(NewDoHClient([]config.DoHServer{
		{Name: "TestDoH", URL: dohSrv.URL + "/dns-query"},
	}, dohSrv.Client()))
	bridge.SetBuiltInDoH(true, nil)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if startErr := bridge.Start(ctx); startErr != nil {
		t.Fatalf("bridge Start: %v", startErr)
	}
	defer func() { _ = bridge.Stop(context.Background()) }()

	// Query private zone over UDP.
	respBuf := make([]byte, 1500)
	qPriv := buildTestDNSQuery(t, 0x2222, "git.corp.local.")
	n, err := dialAndExchangeUDP(bridge.ListenAddr(), qPriv, respBuf, 0x2222)
	if err != nil || n == 0 {
		t.Fatalf("private zone UDP query failed: n=%d err=%v", n, err)
	}

	// Query public domain -> handled via BuiltInDoH.
	qPub := buildTestDNSQuery(t, 0x3333, "public.example.org.")
	n, err = dialAndExchangeUDP(bridge.ListenAddr(), qPub, respBuf, 0x3333)
	if err != nil || n == 0 {
		t.Fatalf("public DoH UDP query failed: n=%d err=%v", n, err)
	}

	var sawZone, sawDoH bool
	deadline := time.After(2 * time.Second)
	for i := 0; i < 2; i++ {
		select {
		case ev := <-eventsCh:
			if ev.Domain == "git.corp.local" && ev.Upstream == "zone:corp.local" {
				sawZone = true
			}
			if ev.Domain == "public.example.org" && ev.Upstream == "doh:TestDoH" {
				sawDoH = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for DNS QueryEvents")
		}
	}
	if !sawZone || !sawDoH {
		t.Fatalf("expected both zone:corp.local and doh:TestDoH events, got sawZone=%v sawDoH=%v", sawZone, sawDoH)
	}
}
