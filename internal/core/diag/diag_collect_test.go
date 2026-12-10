// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package diag

import (
	"strings"
	"testing"
)

func TestSanitizeSecrets_ExtendedPatternsAndBoundedBuffer(t *testing.T) {
	t.Parallel()

	raw := strings.Join([]string{
		`private_key=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef`,
		`preshared_key=fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210`,
		`header_protection_key=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa`,
		`"client_priv_key": "SUPER_SECRET_B64_KEY="`,
		`Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.secret`,
		`API_TOKEN=my-secret-token-value`,
		`link=vpn://AAAc83ja7Vldc5O3Ev4rmXd61yTo-yNTOhNCqQOEukk4w==`,
	}, "\n")

	cleaned := string(SanitizeSecrets([]byte(raw)))
	for _, leaked := range []string{
		"0123456789abcdef",
		"fedcba9876543210",
		"aaaaaaaaaaaaaaaa",
		"SUPER_SECRET_B64_KEY",
		"eyJhbGciOiJIUzI1NiJ9",
		"my-secret-token-value",
		"AAAc83ja7Vldc5O3Ev4rmXd61yTo",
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
