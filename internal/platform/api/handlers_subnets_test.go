// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
)

func TestAPI_SubnetsGetPutLockoutAndHotApply(t *testing.T) {
	origLAN := apiLocalLANPrefixes
	t.Cleanup(func() { apiLocalLANPrefixes = origLAN })
	apiLocalLANPrefixes = func(string) []netip.Prefix {
		return []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	}

	srv, mgr := newTestAPIServer(t, "test-pass-123")
	h := srv.Handler()

	// Authenticate session.
	loginRec := doAPIReq(h, http.MethodPost, "/api/v1/auth/login", `{"password":"test-pass-123"}`, nil, true)
	if loginRec.Code != http.StatusOK || len(loginRec.Result().Cookies()) == 0 {
		t.Fatalf("login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	cookie := loginRec.Result().Cookies()[0]

	// Initial GET returns empty subnets and detected LAN prefix.
	getRec := doAPIReq(h, http.MethodGet, "/api/v1/network/subnets", "", cookie, false)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET subnets failed: %d %s", getRec.Code, getRec.Body.String())
	}
	var getResp struct {
		Subnets       []any    `json:"subnets"`
		LocalLANCIDRs []string `json:"local_lan_cidrs"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("unmarshal GET response: %v", err)
	}
	if len(getResp.Subnets) != 0 || len(getResp.LocalLANCIDRs) != 1 || getResp.LocalLANCIDRs[0] != "192.168.1.0/24" {
		t.Fatalf("unexpected GET payload: %+v", getResp)
	}

	// PUT overlapping LAN subnet must be rejected (anti-lockout).
	lockRec := doAPIReq(h, http.MethodPut, "/api/v1/network/subnets",
		`{"subnets":[{"cidr":"192.168.1.0/24","route_id":1}]}`, cookie, true)
	if lockRec.Code != http.StatusBadRequest || !strings.Contains(lockRec.Body.String(), "self-lockout") {
		t.Fatalf("expected 400 self-lockout, got %d %s", lockRec.Code, lockRec.Body.String())
	}

	// PUT valid site-to-site subnets persists canonicalized CIDRs and hot-applies to FirewallManager.
	putRec := doAPIReq(h, http.MethodPut, "/api/v1/network/subnets",
		`{"subnets":[{"cidr":"10.50.1.9/16","route_id":1,"comment":"HQ"},{"cidr":"172.20.0.0/16","route_id":2}]}`,
		cookie, true)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT subnets failed: %d %s", putRec.Code, putRec.Body.String())
	}

	saved := mgr.Get().Network.SiteToSiteSubnets
	if len(saved) != 2 || saved[0].CIDR != "10.50.0.0/16" || saved[1].CIDR != "172.20.0.0/16" || saved[1].RouteID != 2 {
		t.Fatalf("unexpected saved subnets: %+v", saved)
	}

	mockMgr, ok := srv.deps.NetMgr.(*netstacktest.MockManager)
	if !ok {
		t.Fatalf("expected *netstacktest.MockManager, got %T", srv.deps.NetMgr)
	}
	if len(mockMgr.FirewallMock.SubnetRules) != 2 {
		t.Fatalf("expected 2 hot-applied subnet rules, got %+v", mockMgr.FirewallMock.SubnetRules)
	}
	if mockMgr.FirewallMock.SubnetRules[0].Fwmark != 0x64 || mockMgr.FirewallMock.SubnetRules[1].Fwmark != 0x65 {
		t.Errorf("unexpected fwmarks: %+v", mockMgr.FirewallMock.SubnetRules)
	}
}
