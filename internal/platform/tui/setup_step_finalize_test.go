// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"context"
	"os"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func TestSaveAndActivateSetup_SavesAmnisJSON(t *testing.T) {
	log := logger.NewDiscard()
	configPath := t.TempDir() + "/amnis.json"

	mgr := config.NewManager(log).WithPath(configPath)
	state := &SetupContext{
		SelectedULMs: map[string]bool{"itdog-inside": true},
		DisableIPv6:  true,
		ForceDoH:     true,
	}

	if _, err := mgr.Load(""); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := saveAndActivateSetup(context.Background(), state, mgr); err != nil {
		t.Fatalf("saveAndActivateSetup failed: %v", err)
	}
	if _, err := os.Stat(configPath); err != nil {
		t.Fatalf("config file not created: %v", err)
	}

	loaded, err := mgr.Load(configPath)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if len(loaded.ULM.Providers) != 1 || loaded.DNS.Mode != config.DefaultDNSMode || loaded.DNS.ListenPort != config.DefaultListenPort {
		t.Errorf("unexpected loaded config: %+v", loaded)
	}
}

func TestSaveAndActivateSetup_InvalidPathReturnsError(t *testing.T) {
	badMgr := config.NewManager(logger.NewDiscard()).WithPath("/non/existent/path/amnis.json")
	state := &SetupContext{SelectedULMs: map[string]bool{"itdog-inside": true}}
	if err := saveAndActivateSetup(context.Background(), state, badMgr); err == nil {
		t.Fatal("expected error when saving to invalid manager")
	}
}
