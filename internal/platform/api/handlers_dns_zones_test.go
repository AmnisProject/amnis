// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestAPI_DNSConfigBuiltInDoHAndSplitZones(t *testing.T) {
	t.Parallel()

	srv, mgr := newTestAPIServer(t, "test-pass-123")
	h := srv.Handler()

	loginRec := doAPIReq(h, http.MethodPost, "/api/v1/auth/login", `{"password":"test-pass-123"}`, nil, true)
	if loginRec.Code != http.StatusOK || len(loginRec.Result().Cookies()) == 0 {
		t.Fatalf("login failed: %d", loginRec.Code)
	}
	cookie := loginRec.Result().Cookies()[0]

	// Invalid split zone upstream (hostname instead of IP) rejected with 400.
	badRec := doAPIReq(h, http.MethodPut, "/api/v1/dns/config",
		`{"disable_ipv6":true,"force_doh":true,"builtin_doh":true,"split_zones":[{"domain":"corp.local","upstream":"ns.corp.local"}]}`,
		cookie, true)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid zone upstream, got %d %s", badRec.Code, badRec.Body.String())
	}

	// Valid PUT updates builtin_doh and canonicalizes split_zones.
	putRec := doAPIReq(h, http.MethodPut, "/api/v1/dns/config",
		`{"disable_ipv6":true,"force_doh":true,"builtin_doh":true,"split_zones":[{"domain":"Corp.Local.","upstream":"10.50.0.53"}]}`,
		cookie, true)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT dns config failed: %d %s", putRec.Code, putRec.Body.String())
	}

	cfg := mgr.Get()
	if !cfg.DNS.BuiltInDoH || len(cfg.DNS.SplitZones) != 1 || cfg.DNS.SplitZones[0].Domain != "corp.local" || cfg.DNS.SplitZones[0].Upstream != "10.50.0.53:53" {
		t.Fatalf("unexpected persisted DNS config: %+v", cfg.DNS)
	}

	// Legacy PUT omitting builtin_doh and split_zones preserves them.
	legacyRec := doAPIReq(h, http.MethodPut, "/api/v1/dns/config",
		`{"disable_ipv6":false,"force_doh":true}`, cookie, true)
	if legacyRec.Code != http.StatusOK {
		t.Fatalf("legacy PUT failed: %d %s", legacyRec.Code, legacyRec.Body.String())
	}
	cfg2 := mgr.Get()
	if !cfg2.DNS.BuiltInDoH || len(cfg2.DNS.SplitZones) != 1 {
		t.Fatalf("legacy PUT clobbered builtin_doh/split_zones: %+v", cfg2.DNS)
	}

	// GET returns builtin_doh and split_zones.
	getRec := doAPIReq(h, http.MethodGet, "/api/v1/dns/config", "", cookie, false)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET dns config failed: %d", getRec.Code)
	}
	var payload struct {
		BuiltInDoH bool `json:"builtin_doh"`
		SplitZones []struct {
			Domain   string `json:"domain"`
			Upstream string `json:"upstream"`
		} `json:"split_zones"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal GET: %v", err)
	}
	if !payload.BuiltInDoH || len(payload.SplitZones) != 1 || payload.SplitZones[0].Domain != "corp.local" {
		t.Fatalf("unexpected GET payload: %+v", payload)
	}
}
