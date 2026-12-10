// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package diag

import (
	"strings"
	"testing"
)

func TestSanitizeSecrets_ExtendedPatternsAndBoundedBuffer(t *testing.T) {
	t.Parallel()

	hexPriv := strings.Repeat("a1", 32)
	hexPSK := strings.Repeat("b2", 32)
	hexHPK := strings.Repeat("c3", 32)
	b64Key := "dGVzdC1" + strings.Repeat("A", 36) + "="
	bearerTok := "dGVzdC1" + strings.Repeat("B", 20)
	vpnPayload := "dGVzdC1" + strings.Repeat("C", 30) + "=="

	raw := strings.Join([]string{
		"private_key=" + hexPriv,
		"preshared_key=" + hexPSK,
		"header_protection_key=" + hexHPK,
		`"client_priv_key": "` + b64Key + `"`,
		"Authorization: Bearer " + bearerTok,
		"API_TOKEN=test-dummy-token",
		"link=vpn://" + vpnPayload,
	}, "\n")

	cleaned := string(SanitizeSecrets([]byte(raw)))
	for _, leaked := range []string{
		hexPriv[:16],
		hexPSK[:16],
		hexHPK[:16],
		b64Key,
		bearerTok,
		"test-dummy-token",
		vpnPayload,
	} {
		if strings.Contains(cleaned, leaked) {
			t.Errorf("secret %q leaked after SanitizeSecrets:\n%s", leaked, cleaned)
		}
	}

	lb := &limitedBuffer{limit: 10}
	_, _ = lb.Write([]byte("0123456789ABCDEF"))
	if !lb.truncated || lb.buf.String() != "0123456789" {
		t.Fatalf("limitedBuffer failed: truncated=%v data=%q", lb.truncated, lb.buf.String())
	}
}
