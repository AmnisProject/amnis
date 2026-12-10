// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const (
	storeTestPrivKey = "dGVzdC1wcml2YXRlLWtleS1hd2czMS0wMDAwMDAwMDA="
	storeTestPubKey  = "dGVzdC1wdWJsaWMta2V5LWF3ZzMxLTAwMDAwMDAwMDA="
	storeTestHPK     = "dGVzdC1ocGsta2V5LWF3ZzMxLW1vZGVhLTAwMDAwMDA="
)

type mockFetcher struct{}

func (m *mockFetcher) FetchConfig(_ context.Context, source string) ([]byte, error) {
	return []byte(source), nil
}

func TestStore_AddAndList(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	store := NewStore(tmpDir, &mockFetcher{}, logger.NewDiscard())

	// 1. Legacy AWG (< 3.1 without HeaderProtectionKey) must be rejected.
	legacyData := "[Interface]\nPrivateKey = " + storeTestPrivKey + "\n[Peer]\nPublicKey = " + storeTestPubKey + "\nEndpoint = 198.51.100.1:51820\n"
	if _, err := store.Add("legacy", []byte(legacyData)); err == nil {
		t.Fatal("expected legacy profile (< AWG 3.1) to be rejected")
	}

	// 2. Empty/invalid profile name must be rejected.
	awgData := "[Interface]\nPrivateKey = " + storeTestPrivKey + "\nHeaderProtectionKey = " + storeTestHPK +
		"\n[Peer]\nPublicKey = " + storeTestPubKey + "\nEndpoint = 198.51.100.1:51820\n"
	if _, err := store.Add("...", []byte(awgData)); err == nil {
		t.Fatal("expected empty sanitized profile name to be rejected")
	}

	// 3. Add valid AWG 3.1 Mode A configs.
	name1, err := store.Add("warp", []byte(awgData))
	if err != nil {
		t.Fatalf("failed to add AWG 3.1 profile: %v", err)
	}
	if name1 != "warp.conf" {
		t.Errorf("got %q, want warp.conf", name1)
	}

	awg31Data := "[Interface]\nPrivateKey = " + storeTestPrivKey + "\nJc = 4\nHeaderProtectionKey = " + storeTestHPK +
		"\n[Peer]\nPublicKey = " + storeTestPubKey + "\nEndpoint = 198.51.100.10:42791\n"
	name2, err := store.Add("example-edge", []byte(awg31Data))
	if err != nil {
		t.Fatalf("failed to add AWG 3.1 profile: %v", err)
	}
	if name2 != "example-edge.conf" {
		t.Errorf("got %q, want example-edge.conf", name2)
	}

	// 4. Verify List.
	list, err := store.List()
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("expected 2 profiles, got %d", len(list))
	}

	// 5. Verify 0600 permissions (no world-readable private keys).
	info, err := os.Stat(filepath.Join(tmpDir, "warp.conf"))
	if err != nil {
		t.Fatalf("warp.conf was not physically saved: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("profile permissions = %o, want 0600", info.Mode().Perm())
	}
}

func TestStore_SanitizeName(t *testing.T) {
	t.Parallel()

	store := &Store{}
	tests := []struct {
		input    string
		expected string
	}{
		{"My Config", "my-config"},
		{"Profile.conf", "profile"},
		{"Dirty@#Name", "dirtyname"},
		{"...", ""},
	}

	for _, tt := range tests {
		if res := store.sanitizeName(tt.input); res != tt.expected {
			t.Errorf("sanitizeName(%q) = %q, want %q", tt.input, res, tt.expected)
		}
	}
}
