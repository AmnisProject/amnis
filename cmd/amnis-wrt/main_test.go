// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func setupTestOpenWrtPaths(t *testing.T) {
	t.Helper()
	prev := platform.DefaultPaths()
	t.Cleanup(func() { platform.SetDefaultPaths(prev) })

	tmp := t.TempDir()
	p := platform.OpenWrtPaths()
	p.ConfigDir = filepath.Join(tmp, "etc", "amnis")
	p.ConfigFile = filepath.Join(p.ConfigDir, "amnis.json")
	p.EnvFile = filepath.Join(p.ConfigDir, "amnis.env")
	p.VPNProfilesDir = filepath.Join(p.ConfigDir, "vpn")
	p.CustomDomainsFile = filepath.Join(p.ConfigDir, "custom_domains.list")
	p.CustomBypassFile = filepath.Join(p.ConfigDir, "custom_bypass.list")
	p.DiagArchiveFile = filepath.Join(p.ConfigDir, "diag.tar.gz")
	p.DataDir = filepath.Join(tmp, "var", "lib", "amnis")
	p.CacheDir = filepath.Join(tmp, "var", "cache", "amnis")
	p.LogFile = filepath.Join(tmp, "var", "log", "amnis.log")
	p.QueryLogFile = filepath.Join(tmp, "var", "log", "amnis-queries.log")
	p.PIDFile = filepath.Join(tmp, "var", "run", "amnis.pid")
	p.InitScript = filepath.Join(tmp, "etc", "init.d", "amnis")
	platform.SetDefaultPaths(p)
}

func TestInitSetsOpenWrtPathsAndDefaultBridge(t *testing.T) {
	p := platform.DefaultPaths()
	if p.Platform != "openwrt" {
		t.Fatalf("Platform = %q, want openwrt", p.Platform)
	}
	if p.DefaultBridge != "br-lan" {
		t.Fatalf("DefaultBridge = %q, want br-lan", p.DefaultBridge)
	}
	cfg := config.Default()
	if cfg.Network.AnchorInterface != "br-lan" {
		t.Fatalf("config.Default().Network.AnchorInterface = %q, want br-lan", cfg.Network.AnchorInterface)
	}
}

func TestRunVersionHelpAndUnknown(t *testing.T) {
	if err := run([]string{"version"}); err != nil {
		t.Fatalf("version failed: %v", err)
	}
	if err := run([]string{"help"}); err != nil {
		t.Fatalf("help failed: %v", err)
	}
	if err := run([]string{"no-such-command"}); err == nil {
		t.Fatal("expected error for unknown command")
	}
}

func TestServiceStatePauseResume(t *testing.T) {
	setupTestOpenWrtPaths(t)

	if isServicePaused() {
		t.Fatal("expected not paused initially")
	}
	if err := writeServiceState("paused"); err != nil {
		t.Fatalf("writeServiceState(paused): %v", err)
	}
	if !isServicePaused() {
		t.Fatal("expected paused after writeServiceState(paused)")
	}
	if err := writeServiceState("running"); err != nil {
		t.Fatalf("writeServiceState(running): %v", err)
	}
	if isServicePaused() {
		t.Fatal("expected not paused after writeServiceState(running)")
	}
}

func TestCLIDNSRouteAndULMCommands(t *testing.T) {
	setupTestOpenWrtPaths(t)
	app := newApp(logger.NewDiscard())
	ctx := context.Background()

	// Remove default remote community provider URL so unit tests remain 100% offline/hermetic.
	_, mgr := app.config()
	_ = mgr.Update(func(c *config.AmnisConfig) error {
		c.ULM.Providers = nil
		return nil
	})

	if err := dispatchCommand(ctx, []string{"dns", "add", "https://dns.example.com/dns-query", "--name", "TestDoH"}, app); err != nil {
		t.Fatalf("dns add: %v", err)
	}
	if err := dispatchCommand(ctx, []string{"dns", "zone", "add", "corp.local", "10.50.0.53:53"}, app); err != nil {
		t.Fatalf("dns zone add: %v", err)
	}
	if err := dispatchCommand(ctx, []string{"route", "add", "10.50.0.0/16", "--route", "2", "--comment", "Office"}, app); err != nil {
		t.Fatalf("route add: %v", err)
	}
	if err := dispatchCommand(ctx, []string{"ulm", "add-list", "amnis-ai-dev"}, app); err != nil {
		t.Fatalf("ulm add-list: %v", err)
	}

	cfg, _ := app.config()
	if len(cfg.DNS.SplitZones) != 1 || cfg.DNS.SplitZones[0].Domain != "corp.local" {
		t.Fatalf("unexpected split zones: %+v", cfg.DNS.SplitZones)
	}
	if len(cfg.Network.SiteToSiteSubnets) != 1 || cfg.Network.SiteToSiteSubnets[0].CIDR != "10.50.0.0/16" {
		t.Fatalf("unexpected s2s routes: %+v", cfg.Network.SiteToSiteSubnets)
	}

	if err := dispatchCommand(ctx, []string{"dns", "zone", "del", "corp.local"}, app); err != nil {
		t.Fatalf("dns zone del: %v", err)
	}
	if err := dispatchCommand(ctx, []string{"route", "del", "10.50.0.0/16"}, app); err != nil {
		t.Fatalf("route del: %v", err)
	}
	if err := dispatchCommand(ctx, []string{"ulm", "remove-list", "amnis-ai-dev"}, app); err != nil {
		t.Fatalf("ulm remove-list: %v", err)
	}
}

func TestConfigureOpenWrtDNSBridge_AutoBuiltInDoH(t *testing.T) {
	setupTestOpenWrtPaths(t)
	cfg := config.Default()
	cfg.DNS.ForceDoH = true
	cfg.DNS.BuiltInDoH = false
	cfg.DNS.LocalUpstream = ""

	l := logger.NewDiscard()
	coord := cli.NewULMCoordinator(cfg, nil, l)
	_ = coord.Boot(context.Background(), func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) })
	bridge := dns.NewAmnisDNSBridge(coord, nil, l)
	cli.ConfigureDNSBridge(bridge, cfg, 9753, true)

	if bridge.ListenAddr() != "127.0.0.1:9753" {
		t.Fatalf("ListenAddr = %q, want 127.0.0.1:9753", bridge.ListenAddr())
	}
}

func TestUnregisterOpenWrtPackage_OPKG(t *testing.T) {
	oldLook, oldExec := pkgLookPath, pkgExec
	t.Cleanup(func() {
		pkgLookPath = oldLook
		pkgExec = oldExec
	})

	var calls []string
	pkgLookPath = func(file string) (string, error) {
		if file == "opkg" {
			return "/bin/opkg", nil
		}
		return "", exec.ErrNotFound
	}
	pkgExec = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		calls = append(calls, name+" "+strings.Join(args, " "))
		if len(args) >= 1 && args[0] == "status" {
			return exec.CommandContext(ctx, "printf", "Package: amnis\nStatus: install user installed\n")
		}
		return exec.CommandContext(ctx, "true")
	}

	unregisterOpenWrtPackage(context.Background())

	if len(calls) != 2 || calls[0] != "/bin/opkg status amnis" || calls[1] != "/bin/opkg remove amnis" {
		t.Fatalf("unexpected opkg calls: %v", calls)
	}
}
