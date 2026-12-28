// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/rci/flex"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
)

func isolateServiceGlobals(t *testing.T, tmp string) {
	t.Helper()
	origScript := serviceScriptPath
	origHook := netfilterHookPath
	origEnv := amnisEnvPath
	origBins := uninstallBinPaths
	origDirs := uninstallDataDirs
	origLogs := uninstallLogGlobs
	origRunner := serviceRunner
	origInstall := installHook
	origRemove := removeHook
	origFlush := flushKernelRules
	origFW := cleanupFirewall
	origRCI := newRCIClient
	origWait := waitDaemonReady

	serviceScriptPath = filepath.Join(tmp, "S96amnis")
	netfilterHookPath = filepath.Join(tmp, "100-amnis-dns")
	amnisEnvPath = filepath.Join(tmp, "amnis.env")
	uninstallBinPaths = []string{filepath.Join(tmp, "amnis")}
	uninstallDataDirs = []string{filepath.Join(tmp, "etc-amnis")}
	uninstallLogGlobs = []string{filepath.Join(tmp, "amnis.log*")}
	serviceRunner = func(_ string, _ ...string) *exec.Cmd { return exec.Command("sh", "-c", "true") }
	installHook = func(_ context.Context, _ keenetic.HookConfig) error { return nil }
	removeHook = func(_ context.Context) {}
	flushKernelRules = func(_ context.Context, _ string, _, _, _ int) {}
	cleanupFirewall = func(_ context.Context, _ *logger.Logger) error { return nil }
	newRCIClient = func(_ *logger.Logger) rci.KeeneticClient { return rcitest.NewMockClient() }
	waitDaemonReady = func(context.Context, time.Duration) bool { return true }

	t.Cleanup(func() {
		serviceScriptPath = origScript
		netfilterHookPath = origHook
		amnisEnvPath = origEnv
		uninstallBinPaths = origBins
		uninstallDataDirs = origDirs
		uninstallLogGlobs = origLogs
		serviceRunner = origRunner
		installHook = origInstall
		removeHook = origRemove
		flushKernelRules = origFlush
		cleanupFirewall = origFW
		newRCIClient = origRCI
		waitDaemonReady = origWait
	})
}

func TestCmdPauseResume_WritesStateFlags(t *testing.T) {
	tmp := t.TempDir()
	isolateServiceGlobals(t, tmp)
	readyWaits := 0
	waitDaemonReady = func(context.Context, time.Duration) bool {
		readyWaits++
		return true
	}

	if err := runService(context.Background(), []string{"pause"}, nil, logger.NewDiscard()); err != nil {
		t.Fatalf("pause failed: %v", err)
	}
	if !isServicePaused() {
		t.Fatal("expected isServicePaused()=true after pause")
	}

	if err := runService(context.Background(), []string{"resume"}, nil, logger.NewDiscard()); err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if isServicePaused() {
		t.Fatal("expected isServicePaused()=false after resume")
	}

	if err := runService(context.Background(), []string{"restart"}, nil, logger.NewDiscard()); err != nil {
		t.Fatalf("restart failed: %v", err)
	}
	if readyWaits != 3 {
		t.Fatalf("expected waitDaemonReady to be called for pause, resume, and restart (BUG-16), got %d", readyWaits)
	}
}

func TestCmdUninstall_HermeticFullAndStandard(t *testing.T) {
	tmp := t.TempDir()
	isolateServiceGlobals(t, tmp)

	binPath := filepath.Join(tmp, "amnis")
	dataDir := filepath.Join(tmp, "etc-amnis")
	logFile := filepath.Join(tmp, "amnis.log")
	_ = os.MkdirAll(dataDir, 0o755)
	_ = os.WriteFile(binPath, []byte("bin"), 0o755)
	_ = os.WriteFile(logFile, []byte("log"), 0o640)
	_ = os.WriteFile(serviceScriptPath, []byte("init"), 0o755)

	mgr := config.NewManager(logger.NewDiscard()).WithPath(filepath.Join(tmp, "amnis.json"))
	_, _ = mgr.Load("")

	if err := uninstallService(context.Background(), mgr, logger.NewDiscard(), true); err != nil {
		t.Fatalf("uninstallService failed: %v", err)
	}
	for _, removed := range []string{binPath, dataDir, logFile, serviceScriptPath} {
		if _, err := os.Stat(removed); !os.IsNotExist(err) {
			t.Errorf("expected %s to be removed on full uninstall", removed)
		}
	}
}

func TestProbeHelpers(t *testing.T) {
	tmp := t.TempDir()
	isolateServiceGlobals(t, tmp)

	if mode := probeModeFromEnv(); mode != "standalone" {
		t.Fatalf("expected default standalone, got %s", mode)
	}
	if err := os.WriteFile(amnisEnvPath, []byte("AMNIS_MODE=standalone\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if mode := probeModeFromEnv(); mode != "standalone" {
		t.Fatalf("expected parsed standalone, got %s", mode)
	}

	cfg := config.Default()
	cfg.DNS.ListenPort = 9853
	if got := probeListenPort(cfg); got != 9853 {
		t.Fatalf("expected custom listen port 9853, got %d", got)
	}
	if got := probeListenPort(nil); got != config.DefaultListenPort {
		t.Fatalf("expected default port, got %d", got)
	}
	if got := dnsHookPath(); got != netfilterHookPath {
		t.Fatalf("expected %s, got %s", netfilterHookPath, got)
	}
}

func TestCmdULM_AddAndRemoveDomainAndCIDR(t *testing.T) {
	tmp := t.TempDir()
	isolateServiceGlobals(t, tmp)
	origCustom := customDomainsPath
	customDomainsPath = filepath.Join(tmp, "custom_domains.list")
	t.Cleanup(func() { customDomainsPath = origCustom })

	mgr := config.NewManager(logger.NewDiscard()).WithPath(filepath.Join(tmp, "amnis.json"))
	cfg, _ := mgr.Load("")

	if err := addCustomDomain("Example.ORG", mgr); err != nil {
		t.Fatalf("addCustomDomain domain failed: %v", err)
	}
	if err := addCustomDomain("198.51.100.0/24", mgr); err != nil {
		t.Fatalf("addCustomDomain CIDR failed: %v", err)
	}
	if err := addCustomDomain("bad domain;rm", mgr); err == nil {
		t.Fatal("expected invalid domain to be rejected")
	}
	if err := removeCustomDomain("example.org"); err != nil {
		t.Fatalf("removeCustomDomain failed: %v", err)
	}
	data, _ := os.ReadFile(customDomainsPath)
	if string(data) != "198.51.100.0/24\n" {
		t.Fatalf("unexpected custom_domains.list content: %q", string(data))
	}
	_ = renderULMList(cfg)

	// Verify add-list and remove-list lifecycle.
	if err := runULM(context.Background(), []string{"add-list", "test-extra", "https://example.com/list.txt"}, mgr.Get(), mgr, nil, logger.NewDiscard()); err != nil {
		t.Fatalf("ulm add-list failed: %v", err)
	}
	if err := runULM(context.Background(), []string{"remove-list", "test-extra"}, mgr.Get(), mgr, nil, logger.NewDiscard()); err != nil {
		t.Fatalf("ulm remove-list failed: %v", err)
	}
	if err := runULM(context.Background(), []string{"remove-list", "missing-id"}, mgr.Get(), mgr, nil, logger.NewDiscard()); err == nil {
		t.Fatal("expected error removing non-existent ULM list")
	}
	if got := parseBridgeID("Bridge2"); got != 2 {
		t.Fatalf("parseBridgeID(Bridge2) = %d, want 2", got)
	}
}

func TestUpdateHelpers_ArchAPIAndSHA256(t *testing.T) {
	arch, sum, err := resolveUpdateArch("mipsle")
	if err != nil || arch != "linux_mipsle_softfloat" || sum != "mipsle" {
		t.Fatalf("unexpected mipsle arch mapping: %s %s (%v)", arch, sum, err)
	}
	if _, _, errBad := resolveUpdateArch("mips"); errBad == nil {
		t.Fatal("expected big-endian mips to be rejected")
	}
	api, isGH, err := deriveReleaseAPIURL("https://git.example.com/org/amnis/")
	if err != nil || isGH || api != "https://git.example.com/api/v1/repos/org/amnis/releases?limit=1" {
		t.Fatalf("unexpected api base: %q isGH=%v err=%v", api, isGH, err)
	}

	tmp := t.TempDir()
	binFile := filepath.Join(tmp, "amnis.tar.gz")
	sumFile := filepath.Join(tmp, "checksums.txt")
	_ = os.WriteFile(binFile, []byte("hello-amnis"), 0o644)
	_ = os.WriteFile(sumFile, []byte("e62238f7d348ae6a74ae095d55ee6247c736d1639627f276841c6acd335dbae8  amnis.tar.gz\n"), 0o644)

	if errVerify := verifyFileSHA256(binFile, "amnis.tar.gz", sumFile); errVerify != nil {
		t.Fatalf("verifyFileSHA256 failed: %v", errVerify)
	}
}

func TestDetectDoctorTunnelIface_ReadsActiveConfig(t *testing.T) {
	cfg := config.Default()
	cfg.Connections = []config.ActiveConnection{
		{ID: "default", Profile: "nl.conf", Interface: "nwg1", Enabled: true},
	}
	if got := diag.DetectTunnelIface(cfg); got != "nwg1" {
		t.Fatalf("expected nwg1, got %s", got)
	}
	cfg.Connections = []config.ActiveConnection{
		{ID: "default", Profile: "Wireguard0", Enabled: true},
	}
	if got := diag.DetectTunnelIface(cfg); got != "nwg0" {
		t.Fatalf("expected nwg0 for Wireguard0 profile, got %s", got)
	}
}

func TestRegisterVPNPayloads_SystemTunnelRegisteredInSupervisor(t *testing.T) {
	cfg := config.Default()
	cfg.Payload.VPNProfilesDir = t.TempDir()
	cfg.Connections = []config.ActiveConnection{
		{ID: "default", Profile: "Wireguard0", RouteID: 1, Enabled: true},
	}
	client := rcitest.NewMockClient()
	client.GetInterfacesFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
		return []rci.InterfaceStatus{
			{ID: "Wireguard0", Type: "Wireguard", Index: 0, Connected: flex.Bool(true)},
		}, nil
	}
	netMgr := netstacktest.NewMockManager()
	l := logger.NewDiscard()
	orch := supervisor.NewManager(l, nil)

	primary := registerVPNPayloads(context.Background(), cfg, nil, l, client, netMgr, orch)
	if primary != "nwg0" {
		t.Fatalf("expected primary VPN interface nwg0, got %q", primary)
	}
	if err := orch.Start(context.Background()); err != nil {
		t.Fatalf("orchestrator.Start failed: %v", err)
	}
	if len(netMgr.PBRMock.Applied) != 1 || netMgr.PBRMock.Applied[0].Interface != "nwg0" {
		t.Fatalf("expected PBR applied to nwg0, got %+v", netMgr.PBRMock.Applied)
	}
	_ = orch.Stop(context.Background())
	if client.Calls["DeleteInterface"] != 0 {
		t.Fatalf("expected system tunnel not deleted on stop, got %d calls", client.Calls["DeleteInterface"])
	}
}
