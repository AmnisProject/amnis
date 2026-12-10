// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetHotspotDevices_PolymorphicInterfaceAndNormalization(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/show/ip/hotspot" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"host": [
				{
					"mac": "AA:BB:CC:DD:EE:01",
					"ip": "192.168.1.42",
					"name": "AppleTV",
					"hostname": "apple-tv",
					"interface": {"id": "Bridge0", "name": "Home", "description": "Home network"},
					"active": true,
					"registered": true,
					"rxbytes": 10240,
					"txbytes": 20480
				},
				{
					"mac": "AA:BB:CC:DD:EE:02",
					"ip": "192.168.1.43",
					"hostname": "laptop-work",
					"interface": "Bridge0",
					"active": "yes",
					"registered": false
				}
			]
		}`))
	}))
	defer srv.Close()

	client := newTestClient(srv.URL)
	devs, err := client.GetHotspotDevices(context.Background())
	if err != nil {
		t.Fatalf("GetHotspotDevices() error = %v", err)
	}
	if len(devs) != 2 {
		t.Fatalf("got %d devices, want 2", len(devs))
	}
	if devs[0].MAC != "aa:bb:cc:dd:ee:01" || devs[0].DisplayName() != "AppleTV" || devs[0].Interface.ID != "Bridge0" || !devs[0].Active.Value() {
		t.Fatalf("unexpected first device: %+v", devs[0])
	}
	if devs[1].MAC != "aa:bb:cc:dd:ee:02" || devs[1].DisplayName() != "laptop-work" || devs[1].Interface.ID != "Bridge0" || !devs[1].Active.Value() {
		t.Fatalf("unexpected second device: %+v", devs[1])
	}
}
