// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package network

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
)

func TestTrustPolicy_ValidateURL(t *testing.T) {
	t.Parallel()
	p := NewDefaultPolicy()

	tests := []struct {
		name    string
		rawURL  string
		wantErr bool
	}{
		{"Allowed Domain", "https://github.com/AmnisProject", false},
		{"Allowed Subdomain", "https://raw.githubusercontent.com/user/repo", false},
		{"Allowed Default OTA Feed Host", "https://amnisproject.github.io/amnis/lists/manifest.json", false},
		{"Blocked Arbitrary GitHub Pages", "https://evil.github.io/amnis/lists/manifest.json", true},
		{"Blocked Domain", "https://malicious.com/config", true},
		{"Insecure Protocol", "http://github.com", true},
		{"SSRF Attempt Local", "https://192.168.1.1/config", true},
		{"SSRF Attempt Loopback", "https://127.0.0.1/etc/shadow", true},
		{"SSRF Unspecified", "https://0.0.0.0/config", true},
		{"SSRF Multicast", "https://224.0.0.1/config", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, _ := url.Parse(tt.rawURL)
			if err := p.ValidateURL(u); (err != nil) != tt.wantErr {
				t.Errorf("ValidateURL() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestTrustPolicy_AllowsCatalogURLs(t *testing.T) {
	t.Parallel()
	p := NewDefaultPolicy()
	cat := catalog.MustLoad()

	base := strings.TrimRight(strings.TrimSpace(cat.FeedBaseURL), "/")
	if base == "" {
		t.Fatal("catalog FeedBaseURL must not be empty")
	}

	checkAllowed := func(t *testing.T, raw string) {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("url.Parse(%q) failed: %v", raw, err)
		}
		if err := p.ValidateURL(u); err != nil {
			t.Errorf("ValidateURL(%q) rejected catalog URL: %v", raw, err)
		}
	}

	t.Run("manifest.json", func(t *testing.T) {
		t.Parallel()
		checkAllowed(t, base+"/manifest.json")
	})

	for _, entry := range cat.All() {
		switch entry.Kind {
		case catalog.KindBuiltin:
			raw := base + "/" + strings.TrimLeft(entry.File, "/")
			t.Run("builtin/"+entry.ID, func(t *testing.T) {
				t.Parallel()
				checkAllowed(t, raw)
			})
		case catalog.KindExternal:
			raw := entry.URL
			t.Run("external/"+entry.ID, func(t *testing.T) {
				t.Parallel()
				checkAllowed(t, raw)
			})
		}
	}
}

func TestTrustPolicy_ValidatePath(t *testing.T) {
	t.Parallel()
	p := NewDefaultPolicy()

	// Create a symlink inside /tmp pointing outside sandbox (/etc/hosts) and a dir symlink (/etc).
	tmpDir := t.TempDir()
	escapeLink := filepath.Join(tmpDir, "escape.conf")
	_ = os.Symlink("/etc/hosts", escapeLink)
	escapeDirLink := filepath.Join(tmpDir, "etc_dir")
	_ = os.Symlink("/etc", escapeDirLink)

	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{"Allowed Opt", "/opt/etc/amnis/vpn/test.conf", false},
		{"Allowed Tmp", "/tmp/amnis_import.conf", false},
		{"Blocked Opt Outside Amnis", "/opt/etc/shadow", true},
		{"Prefix Bypass OptEvil", "/opt_evil/secret.conf", true},
		{"Prefix Bypass TmpEvil", "/tmp_evil/secret.conf", true},
		{"Directory Traversal", "/opt/etc/amnis/../../etc/shadow", true},
		{"Symlink Escape", escapeLink, true},
		{"Nested Nonexistent Under Symlink Escape", filepath.Join(escapeDirLink, "nonexistent", "file.conf"), true},
		{"Root Access", "/etc/shadow", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := p.ValidatePath(tt.path); (err != nil) != tt.wantErr {
				t.Errorf("ValidatePath(%q) error = %v, wantErr %v", tt.path, err, tt.wantErr)
			}
		})
	}
}
