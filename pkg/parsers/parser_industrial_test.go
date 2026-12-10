// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package parsers

import (
	"strings"
	"testing"
)

func TestParse_Industrial_EdgeCases(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"Empty Input", "", true},
		{"Whitespace Only", "   \n\t  ", true},
		{"Invalid INI Header", "[NotInterface]\nKey=Value", true},
		{"Incomplete JSON", `{"containers": [`, true},
		{"Binary Garbage", "\x00\x01\x02\x03\xff", true},
		{"Max Size Limit (1MB)", strings.Repeat("a", MaxConfigSize), true},
		{"Just Above Limit (1MB + 1B)", strings.Repeat("a", MaxConfigSize+1), true},
		{"Malformed Amnezia Link", "vpn://invalid-base64", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Parse(tt.input, nil)
			if (err != nil) != tt.wantErr {
				t.Errorf("Parse() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestParse_LineEndings(t *testing.T) {
	t.Parallel()

	input := "[Interface]\r\nPrivateKey = " + testPrivKey + "\r\nHeaderProtectionKey = " + testHPK +
		"\r\n[Peer]\r\nPublicKey = " + testPubKey + "\r\nEndpoint = 198.51.100.1:51820\r\n"
	cfg, err := Parse(input, nil)
	if err != nil {
		t.Fatalf("Failed to parse config with CRLF: %v", err)
	}
	if cfg.Auth["PrivateKey"] != testPrivKey {
		t.Errorf("PrivateKey = %q, want %q", cfg.Auth["PrivateKey"], testPrivKey)
	}
}
