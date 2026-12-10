// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"fmt"
	"testing"
)

func TestRadixEngine_Industrial_Matching(t *testing.T) {
	e := NewRadixEngine(nil)

	// Seed with typical domains
	e.Add("google.com", 1)
	e.Add("youtube.com", 1)
	e.Add("sub.domain.test", 2)
	e.Add("exact-match.org", 3)

	tests := []struct {
		domain string
		wantID RouteID
		wantOK bool
	}{
		{"google.com", 1, true},
		{"youtube.com", 1, true},
		{"sub.domain.test", 2, true},
		{"google.com.ru", 0, false}, // Partial match should fail
		{"domain.test", 0, false},   // Suffix match only should fail
		{"missing.org", 0, false},
		{"", 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.domain, func(t *testing.T) {
			id, ok := e.Match(tt.domain)
			if ok != tt.wantOK || id != tt.wantID {
				t.Errorf("Match(%s) = (%v, %v), want (%v, %v)", tt.domain, id, ok, tt.wantID, tt.wantOK)
			}
		})
	}
}

func TestRadixEngine_Scale(t *testing.T) {
	e := NewRadixEngine(nil)
	const count = 10000

	// Massive insertion
	for i := 0; i < count; i++ {
		e.Add(fmt.Sprintf("domain-%d.com", i), RouteID(i%255))
	}

	// Spot checks
	if _, ok := e.Match("domain-5000.com"); !ok {
		t.Error("Failed to match domain in large set")
	}

	if _, ok := e.Match("missing.com"); ok {
		t.Error("False positive match in large set")
	}
}

func TestRadixEngine_CaseInsensitivity(t *testing.T) {
	e := NewRadixEngine(nil)
	e.Add("google.com", 1)

	if _, ok := e.Match("GOOGLE.COM"); !ok {
		t.Error("Radix engine should be case-insensitive (Search)")
	}
}
