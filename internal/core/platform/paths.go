// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package platform defines router-agnostic filesystem path profiles and narrow
// platform adapter contracts so internal/core stays decoupled from Keenetic Entware
// or OpenWrt specifics.
package platform

import (
	"path/filepath"
	"sync"
)

// Paths holds all canonical filesystem paths for a target router platform.
type Paths struct {
	Platform          string
	DefaultBridge     string
	ConfigDir         string
	ConfigFile        string
	EnvFile           string
	VPNProfilesDir    string
	CustomDomainsFile string
	CustomBypassFile  string
	DiagArchiveFile   string
	DataDir           string
	CacheDir          string
	LogFile           string
	QueryLogFile      string
	PIDFile           string
	ReadyFile         string
	AmnisBin          string
	AmnisLink         string
	AWGBin            string
	InitScript        string
	NetfilterHook     string
}

// KeeneticEntwarePaths returns the canonical Entware (/opt) filesystem layout
// used on Keenetic routers (MIPSle softfloat and ARM64).
func KeeneticEntwarePaths() *Paths {
	//nolint:gosec // G101: static router filesystem paths, no credentials
	return &Paths{
		Platform:          "keenetic-entware",
		DefaultBridge:     "br0",
		ConfigDir:         "/opt/etc/amnis",
		ConfigFile:        "/opt/etc/amnis/amnis.json",
		EnvFile:           "/opt/etc/amnis/amnis.env",
		VPNProfilesDir:    "/opt/etc/amnis/vpn",
		CustomDomainsFile: "/opt/etc/amnis/custom_domains.list",
		CustomBypassFile:  "/opt/etc/amnis/custom_bypass.list",
		DiagArchiveFile:   "/opt/etc/amnis/amnis-diag-dump.tar.gz",
		DataDir:           "/opt/var/amnis",
		CacheDir:          "/opt/var/amnis/cache",
		LogFile:           "/opt/var/log/amnis.log",
		QueryLogFile:      "/opt/var/log/amnis-queries.log",
		PIDFile:           "/var/run/amnis.pid",
		ReadyFile:         "/var/run/amnis.ready",
		AmnisBin:          "/opt/sbin/amnis",
		AmnisLink:         "/opt/bin/amnis",
		AWGBin:            "/opt/bin/amneziawg-go",
		InitScript:        "/opt/etc/init.d/S96amnis",
		NetfilterHook:     "/opt/etc/ndm/netfilter.d/100-amnis-dns",
	}
}

// OpenWrtPaths returns the canonical filesystem layout for OpenWrt 23.05/24.10+
// (fw4/nftables + procd), prepared for the v1.2 cmd/amnis-wrt target.
func OpenWrtPaths() *Paths {
	//nolint:gosec // G101: static router filesystem paths, no credentials
	return &Paths{
		Platform:          "openwrt",
		DefaultBridge:     "br-lan",
		ConfigDir:         "/etc/amnis",
		ConfigFile:        "/etc/amnis/amnis.json",
		EnvFile:           "/etc/amnis/amnis.env",
		VPNProfilesDir:    "/etc/amnis/vpn",
		CustomDomainsFile: "/etc/amnis/custom_domains.list",
		CustomBypassFile:  "/etc/amnis/custom_bypass.list",
		DiagArchiveFile:   "/etc/amnis/amnis-diag-dump.tar.gz",
		DataDir:           "/var/lib/amnis",
		CacheDir:          "/var/cache/amnis",
		LogFile:           "/var/log/amnis.log",
		QueryLogFile:      "/var/log/amnis-queries.log",
		PIDFile:           "/var/run/amnis.pid",
		ReadyFile:         "/var/run/amnis.ready",
		AmnisBin:          "/usr/sbin/amnis",
		AmnisLink:         "/usr/bin/amnis",
		AWGBin:            "/usr/bin/amneziawg-go",
		InitScript:        "/etc/init.d/amnis",
		NetfilterHook:     "/usr/share/nftables.d/chain-pre/dstnat/100-amnis-dns.nft",
	}
}

var (
	pathsMu      sync.RWMutex
	defaultPaths = *KeeneticEntwarePaths()
)

// DefaultPaths returns a copy of the active platform path profile for this process.
func DefaultPaths() *Paths {
	pathsMu.RLock()
	cp := defaultPaths
	pathsMu.RUnlock()
	return &cp
}

// SetDefaultPaths overrides the process-wide platform path profile.
// Intended to be called once during entrypoint startup or inside isolated tests.
func SetDefaultPaths(p *Paths) {
	if p == nil {
		return
	}
	pathsMu.Lock()
	defaultPaths = *p
	pathsMu.Unlock()
}

// ResetDefaultPaths restores the default Keenetic Entware path profile (for tests).
func ResetDefaultPaths() {
	SetDefaultPaths(KeeneticEntwarePaths())
}

// ListFile returns the full path for a list file inside ConfigDir.
func (p *Paths) ListFile(name string) string {
	return filepath.Join(p.ConfigDir, name)
}

// DiagCollectFiles returns the ordered list of files captured by diagnostic collection.
func (p *Paths) DiagCollectFiles() []string {
	files := []string{
		p.ConfigFile,
		p.ConfigFile + ".bak",
		p.EnvFile,
		p.LogFile,
		p.LogFile + ".1",
		p.QueryLogFile,
		p.QueryLogFile + ".1",
		p.NetfilterHook,
		p.InitScript,
	}
	out := make([]string, 0, len(files))
	for _, f := range files {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// UninstallBins returns the binary and symlink paths removed on full uninstall.
func (p *Paths) UninstallBins() []string {
	candidates := []string{p.AmnisBin, p.AmnisLink, p.AWGBin}
	out := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

// UninstallDataDirs returns configuration and cache directories removed on uninstall.
func (p *Paths) UninstallDataDirs() []string {
	candidates := []string{p.ConfigDir, p.DataDir}
	out := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

// UninstallLogGlobs returns log file glob patterns removed on uninstall.
func (p *Paths) UninstallLogGlobs() []string {
	var out []string
	if p.LogFile != "" {
		out = append(out, p.LogFile+"*")
	}
	if p.QueryLogFile != "" {
		out = append(out, p.QueryLogFile+"*")
	}
	return out
}
