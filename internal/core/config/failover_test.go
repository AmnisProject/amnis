// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"strings"
	"testing"
	"time"
)

func TestFailoverConfigValidateAndDefaults(t *testing.T) {
	t.Parallel()

	relay := &RelayConfig{Enabled: false, Host: "198.51.100.10", Port: 443}
	cases := []struct {
		name    string
		primary string
		relay   *RelayConfig
		cfg     *FailoverConfig
		wantErr string
	}{
		{
			name:    "valid relay_fallback with standby relay",
			primary: "main.conf",
			relay:   relay,
			cfg:     &FailoverConfig{Enabled: true, Mode: FailoverModeRelayFallback},
		},
		{
			name:    "valid backup_profile",
			primary: "main.conf",
			cfg:     &FailoverConfig{Enabled: true, Mode: FailoverModeBackupProfile, BackupProfile: "backup.conf", FailThreshold: 4, CooldownSec: 120, AutoFailback: true, FailbackIntervalSec: 300},
		},
		{
			name:    "disabled allows missing backup/relay",
			primary: "main.conf",
			cfg:     &FailoverConfig{Enabled: false, Mode: FailoverModeBoth},
		},
		{
			name:    "rejects invalid mode",
			primary: "main.conf",
			cfg:     &FailoverConfig{Enabled: true, Mode: "magic"},
			wantErr: "invalid failover mode",
		},
		{
			name:    "rejects backup equal to primary",
			primary: "main.conf",
			cfg:     &FailoverConfig{Enabled: true, Mode: FailoverModeBackupProfile, BackupProfile: "main.conf"},
			wantErr: "cannot match primary",
		},
		{
			name:    "rejects relay_fallback without relay endpoint",
			primary: "main.conf",
			cfg:     &FailoverConfig{Enabled: true, Mode: FailoverModeRelayFallback},
			wantErr: "requires a configured relay",
		},
		{
			name:    "rejects path traversal in backup_profile",
			primary: "main.conf",
			cfg:     &FailoverConfig{Enabled: true, Mode: FailoverModeBackupProfile, BackupProfile: "../etc/passwd"},
			wantErr: "invalid backup_profile",
		},
		{
			name:    "rejects cooldown below 10s",
			primary: "main.conf",
			relay:   relay,
			cfg:     &FailoverConfig{Enabled: true, Mode: FailoverModeRelayFallback, CooldownSec: 5},
			wantErr: "at least 10s",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.cfg.Validate(tc.primary, tc.relay)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
		})
	}

	def := &FailoverConfig{Enabled: true}
	if def.EffectiveMode() != FailoverModeRelayFallback {
		t.Errorf("default mode = %q", def.EffectiveMode())
	}
	if def.EffectiveThreshold() != DefaultFailoverThreshold {
		t.Errorf("default threshold = %d", def.EffectiveThreshold())
	}
	if def.EffectiveCooldown() != time.Duration(DefaultFailoverCooldownSec)*time.Second {
		t.Errorf("default cooldown = %v", def.EffectiveCooldown())
	}
	if def.EffectiveFailbackInterval() != time.Duration(DefaultFailbackIntervalSec)*time.Second {
		t.Errorf("default failback = %v", def.EffectiveFailbackInterval())
	}
}
