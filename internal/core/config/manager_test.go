// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const testBridgeName = "br2"

func TestConfigManager_ACE(t *testing.T) {
	t.Parallel()
	l := logger.NewDiscard()

	t.Run("Atomic Update Integrity and Deep Copy Isolation", func(t *testing.T) {
		t.Parallel()
		configPath := filepath.Join(t.TempDir(), "amnis_atomic.json")
		mgr := NewManager(l).WithPath(configPath)

		if _, err := mgr.Load(""); err != nil {
			t.Fatalf("Load failed: %v", err)
		}

		// Mutating slice on failed transaction must NOT corrupt live state.
		err := mgr.Update(func(cfg *AmnisConfig) error {
			cfg.Connections = append(cfg.Connections, ActiveConnection{ID: "bad", Enabled: true})
			cfg.DNS.ListenPort = -1
			return nil
		})
		if err == nil {
			t.Fatal("expected validation failure for negative DNS port")
		}
		if len(mgr.Get().Connections) != 0 {
			t.Fatalf("failed Update leaked slice mutation into live state: %+v", mgr.Get().Connections)
		}

		// Valid update persists atomically.
		err = mgr.Update(func(cfg *AmnisConfig) error {
			cfg.Network.AnchorInterface = testBridgeName
			cfg.Connections = append(cfg.Connections, ActiveConnection{ID: "edge", Profile: "edge.conf", Enabled: true})
			return nil
		})
		if err != nil {
			t.Fatalf("Update failed: %v", err)
		}

		// Mutating returned snapshot must NOT affect live state.
		snap := mgr.Get()
		snap.Connections[0].ID = "tampered"
		if mgr.Get().Connections[0].ID != "edge" {
			t.Fatal("Get() returned shallow reference instead of deep copy")
		}

		data, err := os.ReadFile(configPath)
		if err != nil {
			t.Fatalf("read config from disk: %v", err)
		}
		var diskCfg AmnisConfig
		if err := json.Unmarshal(data, &diskCfg); err != nil {
			t.Fatalf("unmarshal disk config: %v", err)
		}
		if diskCfg.Network.AnchorInterface != testBridgeName {
			t.Errorf("disk AnchorInterface = %q, want %q", diskCfg.Network.AnchorInterface, testBridgeName)
		}
	})

	t.Run("Recovery from Backup", func(t *testing.T) {
		t.Parallel()
		recoveryPath := filepath.Join(t.TempDir(), "amnis_recovery.json")
		backupPath := recoveryPath + ".bak"

		content := `{"version": 1, "network": {"anchor_interface": "br2"}}`
		if err := os.WriteFile(backupPath, []byte(content), 0o600); err != nil {
			t.Fatalf("write backup: %v", err)
		}

		mgr := NewManager(l).WithPath(recoveryPath)
		cfg, err := mgr.Load("")
		if err != nil {
			t.Fatalf("Recovery load failed: %v", err)
		}
		if cfg.Network.AnchorInterface != "br2" {
			t.Errorf("AnchorInterface = %q, want br2", cfg.Network.AnchorInterface)
		}
	})

	t.Run("Rejects Oversized File Before Full Read", func(t *testing.T) {
		t.Parallel()
		bigPath := filepath.Join(t.TempDir(), "oversized.json")
		big := strings.Repeat(" ", MaxConfigSize+16)
		if err := os.WriteFile(bigPath, []byte(big), 0o600); err != nil {
			t.Fatalf("write oversized file: %v", err)
		}

		mgr := NewManager(l).WithPath(bigPath)
		_, err := mgr.loadFromFile(bigPath)
		if !errors.Is(err, ErrConfigTooLarge) {
			t.Fatalf("expected ErrConfigTooLarge, got %v", err)
		}
	})
}

func TestRelayConfig_ParseValidateAndClone(t *testing.T) {
	t.Parallel()

	relay, err := ParseRelayEndpoint("203.0.113.10:62000")
	if err != nil {
		t.Fatalf("ParseRelayEndpoint valid failed: %v", err)
	}
	if !relay.Enabled || relay.Host != "203.0.113.10" || relay.Port != 62000 || relay.Endpoint() != "203.0.113.10:62000" {
		t.Fatalf("unexpected parsed relay: %+v", relay)
	}

	for _, bad := range []string{"", "203.0.113.10", "203.0.113.10:0", "203.0.113.10:70000", ":62000", "bad host:62000"} {
		if _, err := ParseRelayEndpoint(bad); err == nil {
			t.Errorf("expected ParseRelayEndpoint(%q) to fail", bad)
		}
	}

	cfg := Default()
	cfg.Connections = []ActiveConnection{
		{ID: "default", Profile: "edge.conf", RouteID: 1, Enabled: true, Relay: relay},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate with valid relay failed: %v", err)
	}

	cloned := cfg.Clone()
	cloned.Connections[0].Relay.Host = "198.51.100.99"
	if cfg.Connections[0].Relay.Host != "203.0.113.10" {
		t.Fatal("Clone() did not deep-copy ActiveConnection.Relay")
	}

	cfg.Connections[0].Relay.Port = 0
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected Validate() to reject enabled relay with port 0")
	}
}
