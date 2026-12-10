// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient_InterfaceMethods(t *testing.T) {
	t.Parallel()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/show/interface":
			_, _ = w.Write([]byte(`[{"id": "Bridge0", "state": "up"}]`))
		case "/show/ip/policy":
			_, _ = w.Write([]byte(`[{"name": "Policy1", "description": "test policy"}]`))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer ts.Close()

	client := newTestClient(ts.URL)

	ifaces, err := client.GetInterfaces(context.Background())
	if err != nil || len(ifaces) != 1 || ifaces[0].ID != "Bridge0" {
		t.Fatalf("GetInterfaces failed: ifaces=%+v err=%v", ifaces, err)
	}
	if err = client.DeleteInterface(context.Background(), "nwg0"); err != nil {
		t.Errorf("DeleteInterface failed: %v", err)
	}
	snap, err := client.GetInterfaceSnapshot(context.Background())
	if err != nil || len(snap) != 1 {
		t.Errorf("GetInterfaceSnapshot failed: len=%d err=%v", len(snap), err)
	}
	if err = client.EnsureInterface(context.Background(), InterfaceConfig{Name: "nwg1"}); err != nil {
		t.Errorf("EnsureInterface failed: %v", err)
	}
	policies, err := client.GetPolicies(context.Background())
	if err != nil || len(policies) != 1 || policies[0].Name != "Policy1" {
		t.Errorf("GetPolicies failed: %+v err=%v", policies, err)
	}
	br, err := client.ProvisionSplitWiFiSegment(context.Background(), SplitWiFiConfig{
		SSID:     "Keenetic-Amnis",
		Password: "amnis-vpn-2026",
	})
	if err != nil || br != "Bridge2" {
		t.Fatalf("ProvisionSplitWiFiSegment failed: br=%q err=%v", br, err)
	}
}

func TestClient_ProvisionSplitWiFiSegment_MWSWlan(t *testing.T) {
	t.Parallel()

	var mwsPayload map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/show/interface":
			_, _ = w.Write([]byte(`[{"id":"Bridge0"},{"id":"WifiMaster0"},{"id":"WifiMaster1"}]`))
		case "/show/mws/wlan":
			_, _ = w.Write([]byte(`{"Home":{"band":{"0":{"access-point":{"WifiMaster0/AccessPoint0":{}}}}}}`))
		case "/mws/wlan":
			if err := json.NewDecoder(r.Body).Decode(&mwsPayload); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer ts.Close()

	client := newTestClient(ts.URL)
	br, err := client.ProvisionSplitWiFiSegment(context.Background(), SplitWiFiConfig{
		SSID:     "Keenetic-Amnis",
		Password: "amnis-vpn-2026",
	})
	if err != nil || br != "Bridge2" {
		t.Fatalf("ProvisionSplitWiFiSegment failed: br=%q err=%v", br, err)
	}
	if mwsPayload == nil {
		t.Fatal("expected POST /mws/wlan to be invoked on MWS-capable KeeneticOS")
	}
	if mwsPayload["id"] != "Amnis" || mwsPayload["enable"] != true || mwsPayload["encryption"] != "wpa2" {
		t.Errorf("unexpected mws/wlan payload: %+v", mwsPayload)
	}
	bind, _ := mwsPayload["bind"].(map[string]any)
	if bind["interface"] != "Bridge2" {
		t.Errorf("expected bind.interface=Bridge2, got %+v", bind)
	}
}
