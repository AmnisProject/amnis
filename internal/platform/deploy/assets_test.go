// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package deploy_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/deploy"
)

func TestDeployInitScript_WritesExecutable(t *testing.T) {
	tmpDir := t.TempDir()
	dst := filepath.Join(tmpDir, "etc", "init.d", "S96amnis")

	// Override destination for test
	deploy.SetInitScriptDst(dst)
	defer deploy.SetInitScriptDst(deploy.DefaultInitScriptDst)

	// 4. Init Script Deployment
	ctx := context.Background()
	if err := deploy.InitScript(ctx); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("expected file to exist, got %v", err)
	}

	// Perm() checks only the least significant 9 bits
	if info.Mode().Perm() != 0o755 {
		t.Errorf("expected permissions 0755, got %v", info.Mode().Perm())
	}

	content, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("expected to read file, got %v", err)
	}

	if len(content) == 0 {
		t.Errorf("expected file content to be non-empty")
	}
}

func TestDeployInitScript_DirectoryCreationFails(t *testing.T) {
	// Use a file as a component of the path to cause MkdirAll to fail
	tmpFile, err := os.CreateTemp("", "bad-dir-*")
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	defer func() { _ = os.Remove(tmpFile.Name()) }()

	dst := filepath.Join(tmpFile.Name(), "S96amnis")
	deploy.SetInitScriptDst(dst)
	defer deploy.SetInitScriptDst(deploy.DefaultInitScriptDst)

	ctx := context.Background()
	err = deploy.InitScript(ctx)
	if err == nil {
		t.Errorf("expected error due to invalid directory, got nil")
	}
}

func TestRemoveInitScript(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "S96amnis")
	deploy.SetInitScriptDst(dst)
	t.Cleanup(func() { deploy.SetInitScriptDst(deploy.DefaultInitScriptDst) })

	if err := deploy.InitScript(context.Background()); err != nil {
		t.Fatalf("InitScript failed: %v", err)
	}
	if err := deploy.RemoveInitScript(context.Background()); err != nil {
		t.Fatalf("RemoveInitScript failed: %v", err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Errorf("expected %s to be removed", dst)
	}
	// Removing again must be idempotent.
	if err := deploy.RemoveInitScript(context.Background()); err != nil {
		t.Fatalf("second RemoveInitScript failed: %v", err)
	}
}

func TestDeployAIDomainsList_WritesCuratedDomains(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "amnis", "ai_domains.list")
	deploy.SetAIDomainsDst(dst)
	t.Cleanup(func() { deploy.SetAIDomainsDst(deploy.DefaultAIDomainsDst) })

	if err := deploy.AIDomainsList(context.Background()); err != nil {
		t.Fatalf("AIDomainsList() error = %v", err)
	}

	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("expected file to exist: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("expected permissions 0644, got %v", info.Mode().Perm())
	}

	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	content := string(raw)
	for _, want := range []string{
		"daily-cloudcode-pa.googleapis.com",
		"aicode.googleapis.com",
		"cursor.com",
		"claudeusercontent.com",
		"open-vsx.org",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("expected built-in AI list to contain %q", want)
		}
	}
}

func TestDeployYouTubeDomainsList_WritesCuratedDomains(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "amnis", "youtube_domains.list")
	deploy.SetYouTubeDomainsDst(dst)
	t.Cleanup(func() { deploy.SetYouTubeDomainsDst(deploy.DefaultYouTubeDomainsDst) })

	if err := deploy.YouTubeDomainsList(context.Background()); err != nil {
		t.Fatalf("YouTubeDomainsList() error = %v", err)
	}

	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	content := string(raw)
	for _, want := range []string{
		"youtube.com",
		"googlevideo.com",
		"youtube.googleapis.com",
		"yt4.googleusercontent.com",
		"gvt1.com",
		"signaler-pa.googleapis.com",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("expected built-in YouTube list to contain %q", want)
		}
	}
}

func TestDeployTelegramDomainsList_WritesCuratedDomainsAndCIDRs(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "amnis", "telegram_domains.list")
	deploy.SetTelegramDomainsDst(dst)
	t.Cleanup(func() { deploy.SetTelegramDomainsDst(deploy.DefaultTelegramDomainsDst) })

	if err := deploy.TelegramDomainsList(context.Background()); err != nil {
		t.Fatalf("TelegramDomainsList() error = %v", err)
	}

	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	content := string(raw)
	for _, want := range []string{
		"telegram.org",
		"t.me",
		"cdn-telegram.org",
		"telegram-cdn.org",
		"telesco.pe",
		"telegra.ph",
		"tdesktop.com",
		"fragment.com",
		"149.154.160.0/20",
		"91.108.4.0/22",
		"185.76.151.0/24",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("expected built-in Telegram list to contain %q", want)
		}
	}
}

func TestSyncInitScriptIfExists(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "etc", "init.d", "S96amnis")
	deploy.SetInitScriptDst(dst)
	t.Cleanup(func() { deploy.SetInitScriptDst(deploy.DefaultInitScriptDst) })

	// 1. Non-existent file must not be created.
	if err := deploy.SyncInitScriptIfExists(context.Background()); err != nil {
		t.Fatalf("SyncInitScriptIfExists (missing) error = %v", err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("expected missing init script to remain absent")
	}

	// 2. Outdated script must be updated atomically to match embedded version.
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(dst, []byte("#!/bin/sh\n# legacy S96amnis\n"), 0o755); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := deploy.SyncInitScriptIfExists(context.Background()); err != nil {
		t.Fatalf("SyncInitScriptIfExists (outdated) error = %v", err)
	}
	updated, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(updated), "legacy S96amnis") {
		t.Error("expected outdated S96amnis to be replaced with embedded script")
	}

	// 3. Up-to-date script must remain untouched (idempotent no-op).
	infoBefore, statErr := os.Stat(dst)
	if statErr != nil {
		t.Fatalf("Stat before: %v", statErr)
	}
	if syncErr := deploy.SyncInitScriptIfExists(context.Background()); syncErr != nil {
		t.Fatalf("SyncInitScriptIfExists (identical) error = %v", syncErr)
	}
	infoAfter, statErr := os.Stat(dst)
	if statErr != nil {
		t.Fatalf("Stat after: %v", statErr)
	}
	if !infoBefore.ModTime().Equal(infoAfter.ModTime()) {
		t.Errorf("expected identical S96amnis not to be rewritten on flash")
	}
}
