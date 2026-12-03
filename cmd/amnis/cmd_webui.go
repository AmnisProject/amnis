package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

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
	"github.com/AmnisProject/amnis/internal/platform/tui"
	"github.com/AmnisProject/amnis/internal/platform/updater"
	"github.com/AmnisProject/amnis/internal/platform/webui"
)

func runWebUI(ctx context.Context, args []string, cfg *config.AmnisConfig, mgr *config.Manager, l *logger.Logger) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis webui <status|enable|disable|passwd> [options]",
			"  status                        Show WebUI state, LAN URL, and QR code",
			"  enable [--port N] [--bind br] Enable LAN-only WebUI (prompts for password on first use)",
			"  disable                       Disable WebUI (0 open ports, 0 extra RAM)",
			"  passwd                        Update WebUI admin password and revoke active sessions",
		)
		return nil
	}
	if len(args) == 0 || args[0] == "status" {
		renderWebUIStatus(cfg, false)
		return nil
	}

	switch args[0] {
	case "enable":
		fs := flag.NewFlagSet("webui enable", flag.ContinueOnError)
		port := cfg.WebUI.EffectivePort()
		bind := cfg.WebUI.BindInterface
		fs.IntVar(&port, "port", port, "LAN TCP port (1024..65535)")
		fs.StringVar(&bind, "bind", bind, "LAN bridge interface (default: anchor_interface)")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		hash := cfg.WebUI.PasswordHash
		if hash == "" {
			var err error
			hash, err = promptNewWebUIPassword()
			if err != nil {
				return err
			}
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			c.WebUI.Enabled = true
			c.WebUI.Port = port
			c.WebUI.BindInterface = strings.TrimSpace(bind)
			c.WebUI.PasswordHash = hash
			return nil
		}); err != nil {
			return err
		}
		restartIfDaemonRunning()
		renderWebUIStatus(mgr.Get(), true)
		return nil

	case "disable":
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			c.WebUI.Enabled = false
			return nil
		}); err != nil {
			return err
		}
		restartIfDaemonRunning()
		renderWebUIMessage("  " + tui.BadgeOK("WebUI disabled (0 open ports, 0 extra RAM)."))
		return nil

	case "passwd":
		hash, err := promptNewWebUIPassword()
		if err != nil {
			return err
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			c.WebUI.PasswordHash = hash
			return nil
		}); err != nil {
			return err
		}
		restartIfDaemonRunning()
		renderWebUIMessage("  " + tui.BadgeOK("WebUI admin password updated (all previous sessions revoked)."))
		return nil

	default:
		_ = ctx
		_ = l
		return fmt.Errorf("unknown webui subcommand: %s (expected status|enable|disable|passwd)", args[0])
	}
}

func promptNewWebUIPassword() (string, error) {
	for attempt := 1; attempt <= 3; attempt++ {
		p1, err := tui.ReadPassword(os.Stdout, "  Enter new WebUI admin password (min 8 chars): ")
		if err != nil {
			return "", err
		}
		if len(p1) < 8 {
			renderLines("  " + tui.BadgeErr("Password must be at least 8 characters."))
			continue
		}
		p2, err := tui.ReadPassword(os.Stdout, "  Confirm WebUI admin password: ")
		if err != nil {
			return "", err
		}
		if p1 != p2 {
			renderLines("  " + tui.BadgeErr("Passwords do not match. Please try again."))
			continue
		}
		return api.HashPassword(p1)
	}
	return "", errors.New("password setup aborted after 3 invalid attempts")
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

func renderWebUIStatus(cfg *config.AmnisConfig, showQR bool) {
	if cfg == nil || !cfg.WebUI.Enabled {
		fmt.Println(tui.KV("WebUI", tui.Gray("DISABLED (0 open ports, 0 extra RAM)")))
		fmt.Println(tui.KV("Tip", "Run "+tui.BoldAmber("amnis webui enable")+" to activate"))
		return
	}
	bridge := cfg.WebUI.BindInterface
	if bridge == "" {
		bridge = cfg.Network.AnchorInterface
	}
	addr, addrErr := api.ResolveLANBindAddr(bridge, cfg.WebUI.EffectivePort())
	urlStr := fmt.Sprintf("http://%s/", addr)
	if addrErr != nil || addr == "" {
		urlStr = fmt.Sprintf("http://<router-lan-ip>:%d/ (bridge %s unresolved)", cfg.WebUI.EffectivePort(), bridge)
	}
	pwdState := tui.BadgeOK("configured")
	if cfg.WebUI.PasswordHash == "" {
		pwdState = tui.BadgeWarn("NOT SET (run 'amnis webui passwd')")
	}
	fmt.Println(tui.KV("WebUI", tui.BadgeOK("ENABLED")))
	fmt.Println(tui.KV("URL", tui.BoldCyan(urlStr)))
	fmt.Println(tui.KV("Password", pwdState))
	if showQR && addrErr == nil && addr != "" {
		if qrStr, err := tui.RenderQR(urlStr); err == nil {
			fmt.Println()
			fmt.Print(qrStr)
		}
	}
}

func renderWebUIMessage(msg string) { fmt.Println(msg) }
func renderWebUIPrompt(msg string)  { fmt.Print(msg) }
