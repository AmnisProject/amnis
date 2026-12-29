// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSystemProvider_ID(t *testing.T) {
	t.Parallel()
	if got := NewSystemProvider().ID(); got != "system" {
		t.Errorf("ID() = %q, want system", got)
	}
}

func TestSystemProvider_Provide_Memory(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		meminfoBody   string
		wantUsedMB    int
		wantFreeMB    int
		wantMemParsed bool
	}{
		{
			name:          "MemAvailable preferred",
			meminfoBody:   "MemTotal:       131072 kB\nMemFree:         40000 kB\nMemAvailable:    80000 kB\n",
			wantUsedMB:    (131072 - 80000) / 1024,
			wantFreeMB:    80000 / 1024,
			wantMemParsed: true,
		},
		{
			name:          "MemFree fallback",
			meminfoBody:   "MemTotal:       65536 kB\nMemFree:         20000 kB\n",
			wantUsedMB:    (65536 - 20000) / 1024,
			wantFreeMB:    20000 / 1024,
			wantMemParsed: true,
		},
		{
			name:          "malformed MemTotal",
			meminfoBody:   "MemTotal:       garbage kB\nMemFree:         1024 kB\n",
			wantMemParsed: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			meminfo := filepath.Join(dir, "meminfo")
			loadavg := filepath.Join(dir, "loadavg")
			uptime := filepath.Join(dir, "uptime")
			writeFile(t, meminfo, tt.meminfoBody)
			writeFile(t, loadavg, "0.15 0.25 0.30 2/110 12345\n")
			writeFile(t, uptime, "86400.50 172800.00\n")

			p := &SystemProvider{
				meminfoPath: meminfo,
				loadavgPath: loadavg,
				uptimePath:  uptime,
				bootTime:    time.Now().Add(-10 * time.Second),
			}
			snap := &Snapshot{}
			p.Provide(context.Background(), snap)

			if tt.wantMemParsed {
				if snap.System.MemoryUsedMB != tt.wantUsedMB || snap.System.MemoryFreeMB != tt.wantFreeMB {
					t.Errorf("got (%d,%d), want (%d,%d)", snap.System.MemoryUsedMB, snap.System.MemoryFreeMB, tt.wantUsedMB, tt.wantFreeMB)
				}
			} else if snap.System.MemoryUsedMB != 0 || snap.System.MemoryFreeMB != 0 {
				t.Errorf("expected zero memory on bad input")
			}
			if len(snap.System.LoadAverage) != 3 || snap.System.LoadAverage[0] != 0.15 {
				t.Errorf("unexpected LoadAverage: %v", snap.System.LoadAverage)
			}
			if snap.System.Uptime < 9*time.Second {
				t.Errorf("unexpected uptime: %s", snap.System.Uptime)
			}
			if snap.System.SystemUptime < 24*time.Hour {
				t.Errorf("unexpected system uptime: %s", snap.System.SystemUptime)
			}
			if snap.System.CPUCores < 1 {
				t.Errorf("expected CPUCores >= 1, got %d", snap.System.CPUCores)
			}
		})
	}
}

func TestSystemProvider_Provide_MissingFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := &SystemProvider{
		meminfoPath: filepath.Join(dir, "missing-meminfo"),
		loadavgPath: filepath.Join(dir, "missing-loadavg"),
		bootTime:    time.Now(),
	}
	snap := &Snapshot{}
	p.Provide(context.Background(), snap)
	if snap.System.MemoryUsedMB != 0 || len(snap.System.LoadAverage) != 0 {
		t.Error("expected zero fields for missing /proc files")
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
