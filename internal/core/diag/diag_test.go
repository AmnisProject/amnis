// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package diag

import (
	"context"
	"net"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"golang.org/x/net/dns/dnsmessage"
)

func TestSanitizeAmnisJSONAndSecrets(t *testing.T) {
	t.Parallel()

	rawJSON := `{"version":1,"webui":{"enabled":true,"port":9780,"password_hash":"$2a$10$secretvalue"}}`
	clean := string(SanitizeAmnisJSON([]byte(rawJSON)))
	if strings.Contains(clean, "$2a$10$secretvalue") {
		t.Fatalf("password_hash leaked in sanitized JSON: %s", clean)
	}
	if !strings.Contains(clean, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] placeholder in sanitized JSON: %s", clean)
	}

	rawLog := "PrivateKey = AAAA1234==\nHeaderProtectionKey = BBBB5678==\nnormal=ok"
	cleanLog := string(SanitizeSecrets([]byte(rawLog)))
	if strings.Contains(cleanLog, "AAAA1234") || strings.Contains(cleanLog, "BBBB5678") {
		t.Fatalf("keys leaked in sanitized text: %s", cleanLog)
	}
}

func TestTraceDomain_WithMockLocalDNS(t *testing.T) {
	t.Parallel()

	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ListenPacket: %v", err)
	}
	defer func() { _ = pc.Close() }()

	go func() {
		buf := make([]byte, 512)
		for range 2 {
			n, addr, rerr := pc.ReadFrom(buf)
			if rerr != nil {
				return
			}
			var req dnsmessage.Message
			if uerr := req.Unpack(buf[:n]); uerr != nil || len(req.Questions) == 0 {
				return
			}
			q := req.Questions[0]
			resp := dnsmessage.Message{
				Header:    dnsmessage.Header{ID: req.Header.ID, Response: true},
				Questions: []dnsmessage.Question{q},
			}
			if q.Type == dnsmessage.TypeA {
				resp.Answers = []dnsmessage.Resource{{
					Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60},
					Body:   &dnsmessage.AResource{A: [4]byte{198, 51, 100, 7}},
				}}
			}
			if packed, perr := resp.Pack(); perr == nil {
				_, _ = pc.WriteTo(packed, addr)
			}
		}
	}()

	port := pc.LocalAddr().(*net.UDPAddr).Port
	cfg := config.Default()
	cfg.DNS.ListenPort = port

	res := TraceDomain(
		context.Background(),
		cfg,
		"chatgpt.com",
		func(d string) (ulm.RouteID, bool) {
			if d == "chatgpt.com" {
				return 1, true
			}
			return 0, false
		},
		func(_ context.Context, setName string) ([]string, error) {
			if setName == config.DefaultIPSetName {
				return []string{"198.51.100.7"}, nil
			}
			return nil, nil
		},
	)

	if !res.ULMMatched || res.ULMAction != "unlock" || res.IPSetName != config.DefaultIPSetName {
		t.Fatalf("unexpected ULM trace: %+v", res)
	}
	if len(res.ResolvedIPs) != 1 || res.ResolvedIPs[0] != "198.51.100.7" || res.AAAACount != 0 {
		t.Fatalf("unexpected DNS trace: %+v", res)
	}
	if len(res.IPSetHits) != 1 || res.IPSetHits[0] != "198.51.100.7" {
		t.Fatalf("expected IPSet hit for 198.51.100.7, got %+v", res.IPSetHits)
	}
}
