// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/platform/api"
	"github.com/AmnisProject/amnis/internal/platform/openwrt"
	"github.com/AmnisProject/amnis/internal/platform/termui"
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
	var stdinJSON, useWebUI bool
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
	cfg, mgr := app.config()
	anchor := setup.NormalizeBridgeName(cfg.Network.AnchorInterface)
	return cli.RunWebSetupWizard(ctx, &api.Deps{
		ConfigMgr:     mgr,
		VPNStore:      app.vpnStoreInstance(),
		Platform:      openwrt.NewAPIController(app.netstack(), anchor),
		SetupSvc:      app.newSetupService(mgr),
		StaticHandler: webui.Handler(),
		PIDFile:       cli.ResolvePIDFile(),
		Version:       version,
		Log:           app.log,
	})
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

	disableIPv6 := preset.DisableIPv6 == nil || *preset.DisableIPv6
	forceDoH := preset.ForceDoH == nil || *preset.ForceDoH
	startSvc := preset.StartService == nil || *preset.StartService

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
	cli.RenderLines(
		"  "+termui.BadgeOK("OpenWrt setup preset applied successfully."),
		termui.KV("Bridge", res.Bridge),
		termui.KV("VPN Profile", res.VPNProfile),
		termui.KV("Active Lists", strconv.Itoa(res.ActiveLists)),
		termui.KV("DNS Port", fmt.Sprintf("127.0.0.1:%d", res.ListenPort)),
	)
	return nil
}
