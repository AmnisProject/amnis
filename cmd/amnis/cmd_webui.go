package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/api"
	"github.com/AmnisProject/amnis/internal/platform/deploy"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/updater"
	"github.com/AmnisProject/amnis/internal/platform/webui"
)

func runWebUI(_ context.Context, args []string, cfg *config.AmnisConfig, mgr *config.Manager, _ *logger.Logger) error {
	return cli.RunWebUI(args, cfg, mgr, restartIfDaemonRunning)
}

func newSetupServiceForCLI(mgr *config.Manager, l *logger.Logger) *setup.Service {
	return setup.NewService(setup.Deps{
		ConfigMgr: mgr,
		Log:       l,
		InstallHook: func(hCtx context.Context, spec setup.HookSpec) error {
			return keenetic.InstallNDMHook(hCtx, keenetic.HookConfig{
				Bridge:   spec.Bridge,
				Port:     spec.Port,
				Mode:     spec.Mode,
				VPNIface: spec.VPNIface,
			})
		},
		DeployInit: deploy.InitScript,
		StartService: func(sCtx context.Context) error {
			if _, err := os.Stat(serviceScriptPath); err == nil {
				return exec.CommandContext(sCtx, serviceScriptPath, "restart").Run()
			}
			return nil
		},
	})
}

func attachControlAPI(
	cfg *config.AmnisConfig,
	cfgMgr *config.Manager,
	hub *telemetry.Hub,
	ulmCoord *ulm.Coordinator,
	devTracker *devices.Tracker,
	dnsBridge *dns.AmnisDNSBridge,
	client rci.KeeneticClient,
	netMgr netstack.Manager,
	guard vpn.DataFetcher,
	orchestrator *supervisor.Manager,
	l *logger.Logger,
) {
	if cfg == nil || !cfg.WebUI.Enabled {
		return
	}
	hub.EnableHistory(120)
	srv := api.NewServer(&api.Deps{
		ConfigMgr:  cfgMgr,
		Hub:        hub,
		ULMCoord:   ulmCoord,
		DevTracker: devTracker,
		DNSBridge:  dnsBridge,
		VPNStore:   vpn.NewStore(cfg.Payload.VPNProfilesDir, guard, l),
		Platform:   newKeeneticPlatformAPI(client),
		NetMgr:     netMgr,
		SetupSvc:   newSetupServiceForCLI(cfgMgr, l),
		Updater: updater.NewService(&updater.Config{
			CurrentVersion: version,
			RepoURL:        updater.DefaultReleaseRepo,
			RestartService: func(_ context.Context) error {
				return execServiceCommand("restart")
			},
			Log: l,
		}),
		StaticHandler: webui.Handler(),
		ServiceAction: func(sCtx context.Context, action string) error {
			return runService(sCtx, []string{action}, cfgMgr, l)
		},
		IsPaused: isServicePaused,
		PIDFile:  resolvePIDFile(),
		Version:  version,
		Log:      l,
	})
	dnsBridge.SetEventSink(srv.Broker().PublishDNS)
	orchestrator.Register(srv)
}

func renderWebUIPrompt(msg string) { _, _ = fmt.Fprint(os.Stdout, msg) }
