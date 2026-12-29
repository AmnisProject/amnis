// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func TestManager_LoadFailsClosedOnCorruptConfig_M1(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "amnis.json")

	// Fresh non-existent config still initializes Default() cleanly.
	mgrFresh := NewManager(logger.NewDiscard()).WithPath(cfgPath)
	if cfg, err := mgrFresh.Load(cfgPath); err != nil || cfg == nil {
		t.Fatalf("expected fresh load to succeed with defaults, got cfg=%v err=%v", cfg, err)
	}

	// Corrupt primary with no valid .bak MUST fail closed instead of returning Default().
	if err := os.WriteFile(cfgPath, []byte("{corrupt-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	mgrCorrupt := NewManager(logger.NewDiscard()).WithPath(cfgPath)
	if cfg, err := mgrCorrupt.Load(cfgPath); err == nil || cfg != nil {
		t.Fatalf("expected fail-closed error on corrupt amnis.json without backup, got cfg=%v err=%v", cfg, err)
	}

	// Corrupt primary WITH valid .bak recovers from .bak.
	valid := Default()
	valid.WebUI.PasswordHash = "saved-hash"
	if err := saveConfigAtomic(cfgPath+".bak", valid); err != nil {
		t.Fatal(err)
	}
	cfg, err := mgrCorrupt.Load(cfgPath)
	if err != nil || cfg == nil || cfg.WebUI.PasswordHash != "saved-hash" {
		t.Fatalf("expected recovery from .bak preserving PasswordHash, got cfg=%+v err=%v", cfg, err)
	}
}
