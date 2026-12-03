package network

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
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

func TestTrustPolicy_ValidatePath(t *testing.T) {
	t.Parallel()
	p := NewDefaultPolicy()

	// Create a symlink inside /tmp pointing outside sandbox (/etc/hosts).
	tmpDir := t.TempDir()
	escapeLink := filepath.Join(tmpDir, "escape.conf")
	_ = os.Symlink("/etc/hosts", escapeLink)

	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{"Allowed Opt", "/opt/etc/amnis/vpn/test.conf", false},
		{"Allowed Tmp", "/tmp/amnis_import.conf", false},
		{"Prefix Bypass OptEvil", "/opt_evil/secret.conf", true},
		{"Prefix Bypass TmpEvil", "/tmp_evil/secret.conf", true},
		{"Directory Traversal", "/opt/etc/amnis/../../etc/shadow", true},
		{"Symlink Escape", escapeLink, true},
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
