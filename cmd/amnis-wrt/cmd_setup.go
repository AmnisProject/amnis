package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/platform/api"
	"github.com/AmnisProject/amnis/internal/platform/openwrt"
	"github.com/AmnisProject/amnis/internal/platform/webui"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

type setupPreset struct {
	Bridge           string              `json:"bridge"`
	VPNProfile       string              `json:"vpn_profile"`
	VPNConfigPath    string              `json:"vpn_config_path"`
	Relay            *config.RelayConfig `json:"relay,omitempty"`
	ULMProviders     []string            `json:"ulm_providers"`
	DisableIPv6      *bool               `json:"disable_ipv6,omitempty"`
	ForceDoH         *bool               `json:"force_doh,omitempty"`
	LocalDNSUpstream string              `json:"local_dns_upstream"`
	WebUI            *config.WebUIConfig `json:"webui,omitempty"`
	StartService     *bool               `json:"start_service,omitempty"`
}

func runSetup(ctx context.Context, args []string, app *App) error {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	var presetPath string
	var stdinJSON bool
	var useWebUI bool
	fs.StringVar(&presetPath, "preset", "", "Path to JSON setup preset")
	fs.BoolVar(&stdinJSON, "stdin-json", false, "Read JSON setup preset from stdin")
	fs.BoolVar(&useWebUI, "webui", false, "Launch WebUI one-time setup wizard")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if presetPath != "" || stdinJSON {
		return runPresetSetup(ctx, presetPath, stdinJSON, app)
	}
	_ = useWebUI
	return runWebSetupWizard(ctx, app)
}

func runPresetSetup(ctx context.Context, presetPath string, stdinJSON bool, app *App) error {
	var preset setupPreset
	if stdinJSON {
		if err := json.NewDecoder(os.Stdin).Decode(&preset); err != nil {
			return fmt.Errorf("setup: decode stdin preset: %w", err)
		}
	} else {
		raw, err := os.ReadFile(presetPath)
		if err != nil {
			return fmt.Errorf("setup: read preset %s: %w", presetPath, err)
		}
		if err := json.Unmarshal(raw, &preset); err != nil {
			return fmt.Errorf("setup: parse preset %s: %w", presetPath, err)
		}
	}

	_, mgr := app.config()
	store := app.vpnStoreInstance()
	profileName := strings.TrimSpace(preset.VPNProfile)
	if preset.VPNConfigPath != "" {
		raw, err := os.ReadFile(preset.VPNConfigPath)
		if err != nil {
			return fmt.Errorf("setup: read vpn_config_path %s: %w", preset.VPNConfigPath, err)
		}
		if _, err := parsers.Parse(string(raw), app.log.Logger); err != nil {
			return fmt.Errorf("setup: invalid AWG 3.1+ profile: %w", err)
		}
		if profileName == "" {
			profileName = filepath.Base(preset.VPNConfigPath)
		}
		if _, err := store.Add(profileName, raw); err != nil {
			return fmt.Errorf("setup: store vpn profile: %w", err)
		}
	}

	disableIPv6 := true
	if preset.DisableIPv6 != nil {
		disableIPv6 = *preset.DisableIPv6
	}
	forceDoH := true
	if preset.ForceDoH != nil {
		forceDoH = *preset.ForceDoH
	}
	startSvc := true
	if preset.StartService != nil {
		startSvc = *preset.StartService
	}

	res, err := app.newSetupService(mgr).Apply(ctx, &setup.Plan{
		Bridge:           setup.NormalizeBridgeName(preset.Bridge),
		VPNProfile:       profileName,
		Relay:            preset.Relay,
		ULMProviderIDs:   preset.ULMProviders,
		DisableIPv6:      disableIPv6,
		ForceDoH:         forceDoH,
		LocalDNSUpstream: preset.LocalDNSUpstream,
		WebUI:            preset.WebUI,
		DeployRuntime:    true,
		StartService:     startSvc,
	})
	if err != nil {
		return err
	}
	renderLines(
		"  "+badgeOK("OpenWrt setup preset applied successfully."),
		kvLine("Bridge", res.Bridge),
		kvLine("VPN Profile", res.VPNProfile),
		kvLine("Active Lists", strconv.Itoa(res.ActiveLists)),
		kvLine("DNS Port", fmt.Sprintf("127.0.0.1:%d", res.ListenPort)),
	)
	return nil
}

func runWebSetupWizard(ctx context.Context, app *App) error {
	cfg, mgr := app.config()
	anchor := setup.NormalizeBridgeName(cfg.Network.AnchorInterface)
	doneCh := make(chan struct{}, 1)

	srv := api.NewServer(&api.Deps{
		ConfigMgr:     mgr,
		VPNStore:      app.vpnStoreInstance(),
		Platform:      openwrt.NewAPIController(app.netstack(), anchor),
		SetupSvc:      app.newSetupService(mgr),
		StaticHandler: webui.Handler(),
		PIDFile:       platform.DefaultPaths().PIDFile,
		Version:       version,
		SetupMode:     true,
		OnSetupDone: func() {
			select {
			case doneCh <- struct{}{}:
			default:
			}
		},
		Log: app.log,
	})
	token, err := srv.Auth().IssueSetupToken()
	if err != nil {
		return fmt.Errorf("webui setup: failed to issue token: %w", err)
	}
	if err := srv.Start(ctx); err != nil {
		return fmt.Errorf("webui setup: %w (hint: stop existing daemon or use --preset)", err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Stop(shutCtx)
	}()

	url := fmt.Sprintf("http://%s/?setup=%s", srv.ListenAddr(), token)
	renderLines(
		"",
		"  "+boldCyan("AMNIS OPENWRT WEB-UI SETUP")+" "+dimGray("(one-time LAN link, expires in 30m)"),
		"",
		"    "+boldCyan(url),
		"",
	)
	if qrStr, qErr := renderQR(url); qErr == nil {
		_, _ = fmt.Fprint(os.Stdout, qrStr)
		renderLines("")
	}
	renderLines("  " + dimGray("Waiting for setup completion in browser... Press Ctrl+C to cancel."))

	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ttl := time.NewTimer(30 * time.Minute)
	defer ttl.Stop()

	select {
	case <-doneCh:
		time.Sleep(500 * time.Millisecond)
		renderLines(
			"\n  "+badgeOK("OpenWrt WebUI Setup Complete! Amnis is now running."),
			"  Run "+boldAmber("amnis status")+" or "+boldCyan("amnis doctor")+" to verify.",
		)
		return nil
	case <-ttl.C:
		renderLines("\n  " + badgeWarn("One-time setup link expired after 30 minutes."))
		return nil
	case <-sigCtx.Done():
		renderLines("\n  " + boldAmber("WebUI setup cancelled."))
		return nil
	}
}
