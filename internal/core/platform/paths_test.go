// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package platform

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPathProfiles(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		paths          *Paths
		wantPrefix     string
		wantConfigFile string
		wantInit       string
	}{
		{
			name:           "keenetic-entware",
			paths:          KeeneticEntwarePaths(),
			wantPrefix:     "/opt/",
			wantConfigFile: "/opt/etc/amnis/amnis.json",
			wantInit:       "/opt/etc/init.d/S96amnis",
		},
		{
			name:           "openwrt",
			paths:          OpenWrtPaths(),
			wantPrefix:     "/",
			wantConfigFile: "/etc/amnis/amnis.json",
			wantInit:       "/etc/init.d/amnis",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.paths.Platform != tc.name {
				t.Fatalf("Platform = %q, want %q", tc.paths.Platform, tc.name)
			}
			if tc.paths.ConfigFile != tc.wantConfigFile {
				t.Errorf("ConfigFile = %q, want %q", tc.paths.ConfigFile, tc.wantConfigFile)
			}
			if tc.paths.InitScript != tc.wantInit {
				t.Errorf("InitScript = %q, want %q", tc.paths.InitScript, tc.wantInit)
			}
			if tc.paths.PIDFile != "/var/run/amnis.pid" {
				t.Errorf("PIDFile = %q, want /var/run/amnis.pid (must match S96amnis and amnis.init)", tc.paths.PIDFile)
			}
			if tc.name == "openwrt" && strings.Contains(tc.paths.ConfigFile, "/opt/") {
				t.Errorf("OpenWrt ConfigFile must not use /opt/: %q", tc.paths.ConfigFile)
			}
			if !strings.HasPrefix(tc.paths.ConfigDir, tc.wantPrefix) {
				t.Errorf("ConfigDir %q missing prefix %q", tc.paths.ConfigDir, tc.wantPrefix)
			}
			if got := tc.paths.ListFile("ai_domains.list"); got != filepath.Join(tc.paths.ConfigDir, "ai_domains.list") {
				t.Errorf("ListFile = %q", got)
			}
			if files := tc.paths.DiagCollectFiles(); len(files) != 9 {
				t.Errorf("DiagCollectFiles len = %d, want 9", len(files))
			}
			if bins := tc.paths.UninstallBins(); len(bins) != 3 {
				t.Errorf("UninstallBins len = %d, want 3", len(bins))
			}
			if dirs := tc.paths.UninstallDataDirs(); len(dirs) != 2 {
				t.Errorf("UninstallDataDirs len = %d, want 2", len(dirs))
			}
			if globs := tc.paths.UninstallLogGlobs(); len(globs) != 2 {
				t.Errorf("UninstallLogGlobs len = %d, want 2", len(globs))
			}
		})
	}
}

func TestDefaultPathsOverrideAndReset(t *testing.T) {
	t.Cleanup(ResetDefaultPaths)

	orig := DefaultPaths()
	if orig.Platform != "keenetic-entware" {
		t.Fatalf("initial Platform = %q, want keenetic-entware", orig.Platform)
	}

	ow := OpenWrtPaths()
	SetDefaultPaths(ow)
	if got := DefaultPaths(); *got != *ow {
		t.Fatalf("after SetDefaultPaths got %+v, want %+v", got, ow)
	}

	ResetDefaultPaths()
	if got := DefaultPaths(); *got != *orig {
		t.Fatalf("after ResetDefaultPaths got %+v, want %+v", got, orig)
	}
}
