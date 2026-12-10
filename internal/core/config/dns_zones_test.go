// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"strings"
	"testing"
)

func TestNormalizeSplitDNSZone(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		in           SplitDNSZone
		wantDomain   string
		wantUpstream string
		wantErr      string
	}{
		{
			name:         "normalizes domain case dots and default port",
			in:           SplitDNSZone{Domain: " .Corp.Local. ", Upstream: "10.50.0.53"},
			wantDomain:   "corp.local",
			wantUpstream: "10.50.0.53:53",
		},
		{
			name:         "accepts explicit ip:port",
			in:           SplitDNSZone{Domain: "home.arpa", Upstream: "192.168.1.1:5353"},
			wantDomain:   "home.arpa",
			wantUpstream: "192.168.1.1:5353",
		},
		{
			name:    "rejects empty domain",
			in:      SplitDNSZone{Upstream: "10.50.0.53"},
			wantErr: "domain cannot be empty",
		},
		{
			name:    "rejects hostname as upstream",
			in:      SplitDNSZone{Domain: "corp.local", Upstream: "ns1.corp.local:53"},
			wantErr: "must be an IP address",
		},
		{
			name:    "rejects invalid port",
			in:      SplitDNSZone{Domain: "corp.local", Upstream: "10.50.0.53:99999"},
			wantErr: "invalid upstream port",
		},
		{
			name:    "rejects double dot in domain",
			in:      SplitDNSZone{Domain: "a..corp.local", Upstream: "10.50.0.53"},
			wantErr: "invalid domain",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := NormalizeSplitDNSZone(tc.in)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got.Domain != tc.wantDomain || got.Upstream != tc.wantUpstream {
				t.Errorf("got %+v, want domain=%q upstream=%q", got, tc.wantDomain, tc.wantUpstream)
			}
		})
	}
}

func TestValidateSplitDNSZonesDuplicate(t *testing.T) {
	t.Parallel()
	err := ValidateSplitDNSZones([]SplitDNSZone{
		{Domain: "Corp.Local.", Upstream: "10.50.0.53"},
		{Domain: "corp.local", Upstream: "10.50.0.54"},
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate error, got %v", err)
	}
}
