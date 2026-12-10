// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient_DNSMethods(t *testing.T) {
	t.Parallel()

	var lastPath, lastMethod string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		lastMethod = r.Method
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	client := newTestClient(ts.URL)

	if err := client.ConfigureDoH(context.Background(), []string{"https://dns.google/dns-query"}); err != nil {
		t.Errorf("ConfigureDoH failed: %v", err)
	}
	if err := client.MuteInterfaceDNS(context.Background(), "Bridge0"); err != nil {
		t.Errorf("MuteInterfaceDNS failed: %v", err)
	}
	if err := client.RestoreInterfaceDNS(context.Background(), "Bridge0", []string{"1.1.1.1"}); err != nil {
		t.Errorf("RestoreInterfaceDNS failed: %v", err)
	}
	if err := client.SetDNSOverride(context.Background(), true); err != nil {
		t.Errorf("SetDNSOverride failed: %v", err)
	}
	if lastPath != "/opkg/dns-override" || lastMethod != http.MethodPost {
		t.Errorf("SetDNSOverride sent %s %s, want POST /opkg/dns-override", lastMethod, lastPath)
	}
	if err := client.DisableIPv6(context.Background(), "Bridge0"); err != nil {
		t.Errorf("DisableIPv6 failed: %v", err)
	}
	if err := client.SetIPv6State(context.Background(), false); err != nil {
		t.Errorf("SetIPv6State failed: %v", err)
	}
}
