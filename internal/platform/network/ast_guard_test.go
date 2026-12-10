// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package network

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func TestAstGuard_FetchConfig_Industrial(t *testing.T) {
	var logBuf bytes.Buffer
	l := logger.NewTUI(true, &logBuf, nil)
	policy := NewDefaultPolicy()
	guard := NewAstGuard(l, policy)
	ctx := context.Background()

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "warp.conf")
	_ = os.WriteFile(tmpFile, []byte("PrivateKey = test"), 0o600)

	tests := []struct {
		name    string
		source  string
		wantErr bool
	}{
		{"SSRF Loopback IPv4", "http://127.0.0.1/config", true},
		{"SSRF Loopback Host", "http://localhost/config", true},
		{"SSRF Private Network", "http://192.168.1.1/setup", true},
		{"Path Traversal Root", "/etc/shadow", true},
		{"Path Traversal Relative", "../../amnis.json", true},
		{"Path Traversal Null Byte", "/opt/etc/amnis/\x00/test", true},
		{"Untrusted Domain", "https://malicious-site.com/vpn.conf", true},
		{"Insecure Protocol", "http://github.com/config", true},
		{"Direct Raw String", "PrivateKey = secret_value_should_not_log", false},
		{"Direct VPN URI With Slashes", "vpn://AAAc83ja7Vldc5O3Ev4rmXd61yTo-yNTOhNCqQOEukk4w==", false},
		{"Direct INI Config With CIDR Slash", "[Interface]\nPrivateKey = abc/def=\nAddress = 10.8.1.2/32\n", false},
		{"Allowed Path", tmpFile, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := guard.FetchConfig(ctx, tt.source)
			if (err != nil) != tt.wantErr {
				t.Errorf("FetchConfig() for %q error = %v, wantErr %v", tt.name, err, tt.wantErr)
			}
			if err == nil && len(data) == 0 {
				t.Error("FetchConfig() returned empty data without error")
			}
		})
	}

	// Verify inline private keys are never leaked into debug logs.
	if strings.Contains(logBuf.String(), "secret_value_should_not_log") || strings.Contains(logBuf.String(), "AAAc83ja7Vld") {
		t.Errorf("inline VPN config leaked into debug logs: %s", logBuf.String())
	}
}

func TestDownloader_BlocksSSRFRedirect(t *testing.T) {
	t.Parallel()

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:79/rci/show/version", http.StatusFound)
	}))
	defer ts.Close()

	policy := &TrustPolicy{AllowedDomains: []string{"127.0.0.1"}, AllowedPaths: []string{"/tmp"}}
	d := NewDownloader(logger.NewDiscard(), policy)
	d.client.Transport = ts.Client().Transport

	if _, err := d.Fetch(context.Background(), ts.URL+"/start"); err == nil {
		t.Fatal("expected SSRF redirect to http://127.0.0.1:79 to be blocked")
	}
}

func TestAstGuard_FetchStream_Enforces20MBLimit(t *testing.T) {
	t.Parallel()

	l := logger.NewDiscard()
	policy := NewDefaultPolicy()
	guard := NewAstGuard(l, policy)

	if _, err := guard.FetchStream(context.Background(), "http://127.0.0.1/large-list"); err == nil {
		t.Error("FetchStream should reject insecure/SSRF URL")
	}

	// Verify boundedReadCloser rejects streams exceeding limit.
	rc := &boundedReadCloser{
		rc:        io.NopCloser(strings.NewReader("0123456789X")),
		remaining: 10,
	}
	_, err := io.ReadAll(rc)
	if !errors.Is(err, ErrStreamTooLarge) {
		t.Fatalf("expected ErrStreamTooLarge, got %v", err)
	}
}
