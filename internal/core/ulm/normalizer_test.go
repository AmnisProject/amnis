// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"context"
	"strings"
	"testing"
)

func TestNormalizer_Normalize(t *testing.T) {
	norm := NewNormalizer()
	ctx := context.Background()

	tests := []struct {
		name     string
		input    string
		expected map[string]ContentType
	}{
		{
			name: "mixed formats",
			input: `
				# Comment line
				google.com
				127.0.0.1 twitter.com
				||facebook.com^
				not-a-domain
				президент.рф
				*.wildcard.com
				https://secure.net/path?query=1
			`,
			expected: map[string]ContentType{
				"google.com":                TypeDomain,
				"twitter.com":               TypeDomain,
				"facebook.com":              TypeAdBlock,
				"xn--d1abbgf6aiiy.xn--p1ai": TypeDomain, // президент.рф
				"wildcard.com":              TypeDomain,
				"secure.net":                TypeDomain,
			},
		},
		{
			name:  "idn punycode",
			input: "кириллица.рф",
			expected: map[string]ContentType{
				"xn--80apaahia1b8c.xn--p1ai": TypeDomain,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			results := make(map[string]ContentType)
			err := norm.Normalize(ctx, strings.NewReader(tt.input), func(content string, ct ContentType) {
				results[content] = ct
			})
			if err != nil {
				t.Fatalf("Normalize failed: %v", err)
			}

			if len(results) != len(tt.expected) {
				t.Errorf("expected %d results, got %d", len(tt.expected), len(results))
			}

			for k, v := range tt.expected {
				if results[k] != v {
					t.Errorf("expected %s to be %v, got %v", k, v, results[k])
				}
			}
		})
	}
}

func TestNormalizer_ExtraGitHubFormatsAndURL(t *testing.T) {
	t.Parallel()
	norm := NewNormalizer()
	input := `
		domain:openai.com @cn
		full:chat.openai.com
		ip-cidr:198.51.100.0/24
		address=/youtube.com/127.0.0.1
		ipset=/discord.gg/amnis_unlock
		- DOMAIN-SUFFIX,github.com
		- IP-CIDR,203.0.113.0/24,no-resolve
		{"hostname": "api.anthropic.com"}
	`
	got := make(map[string]ContentType)
	if err := norm.Normalize(context.Background(), strings.NewReader(input), func(c string, ct ContentType) {
		got[c] = ct
	}); err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	want := map[string]ContentType{
		"openai.com":        TypeDomain,
		"chat.openai.com":   TypeDomain,
		"198.51.100.0/24":   TypeCIDR,
		"youtube.com":       TypeDomain,
		"discord.gg":        TypeDomain,
		"github.com":        TypeDomain,
		"203.0.113.0/24":    TypeCIDR,
		"api.anthropic.com": TypeDomain,
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("entry %q = %v, want %v (all=%v)", k, got[k], w, got)
		}
	}

	raw := NormalizeListURL("https://github.com/itdoginfo/allow-domains/blob/main/Russia/inside-raw.lst")
	const wantURL = "https://raw.githubusercontent.com/itdoginfo/allow-domains/main/Russia/inside-raw.lst"
	if raw != wantURL {
		t.Errorf("NormalizeListURL() = %q, want %q", raw, wantURL)
	}
}

func TestRadixEngine_MatchWithSource(t *testing.T) {
	t.Parallel()
	eng := NewRadixEngine(nil).(*radixEngine)
	eng.AddWithSource("youtube.com", RouteDefault, "Amnis YouTube Full")
	eng.AddWithSource("sberbank.ru", RouteBypass, "Amnis RU Direct Bypass")

	id, src, ok := eng.MatchWithSource("rr3.googlevideo.youtube.com")
	if !ok || id != RouteDefault || src != "Amnis YouTube Full" {
		t.Fatalf("MatchWithSource(youtube) = (%d, %q, %v), want (1, Amnis YouTube Full, true)", id, src, ok)
	}
	id, src, ok = eng.MatchWithSource("online.sberbank.ru")
	if !ok || id != RouteBypass || src != "Amnis RU Direct Bypass" {
		t.Fatalf("MatchWithSource(sberbank) = (%d, %q, %v), want (0, Amnis RU Direct Bypass, true)", id, src, ok)
	}
}
