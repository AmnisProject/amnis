// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package tui provides the native ANSI terminal interface and non-interactive setup for Amnis.
package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
	"github.com/AmnisProject/amnis/internal/platform/deploy"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

var (
	installNDMHook   = keenetic.InstallNDMHook
	deployInitScript = deploy.InitScript
	presetEnvPath    = platform.DefaultPaths().EnvFile
)

type setupDeps struct {
	hookInstaller    func(context.Context, keenetic.HookConfig) error
	initScriptDeploy func(context.Context) error
	builtinDeploy    func(ctx context.Context, id string) error
	envPath          string
}

func defaultSetupDeps() setupDeps {
	return setupDeps{
		hookInstaller:    installNDMHook,
		initScriptDeploy: deployInitScript,
		builtinDeploy: func(ctx context.Context, id string) error {
			return catalog.MustLoad().SyncBuiltin(ctx, id, "")
		},
		envPath: presetEnvPath,
	}
}

func withSetupDeps(
	hookInstaller func(context.Context, keenetic.HookConfig) error,
	initScriptDeploy func(context.Context) error,
	envPath string,
) setupDeps {
	return setupDeps{
		hookInstaller:    hookInstaller,
		initScriptDeploy: initScriptDeploy,
		builtinDeploy: func(ctx context.Context, id string) error {
			return catalog.MustLoad().SyncBuiltin(ctx, id, "")
		},
		envPath: envPath,
	}
}

// SetupPreset defines the schema for non-interactive JSON setup.
type SetupPreset struct {
	Bridge            string   `json:"bridge"`
	SplitWiFiSSID     string   `json:"split_wifi_ssid,omitempty"`
	SplitWiFiPassword string   `json:"split_wifi_password,omitempty"`
	SplitWiFiSubnet   string   `json:"split_wifi_subnet,omitempty"`
	VPNProfile        string   `json:"vpn_profile"`
	VPNRelay          string   `json:"vpn_relay,omitempty"`
	ULMProviders      []string `json:"ulm_providers"`
	DisableIPv6       *bool    `json:"disable_ipv6,omitempty"`
	ForceDoH          *bool    `json:"force_doh,omitempty"`
	LocalDNSUpstream  string   `json:"local_dns_upstream,omitempty"`
}

// RunPresetSetup executes a non-interactive setup using a preset configuration.
func RunPresetSetup(ctx context.Context, preset *SetupPreset, mgr *config.Manager, l *logger.Logger) error {
	return runPresetSetup(ctx, preset, mgr, l, defaultSetupDeps())
}

func runPresetSetup(ctx context.Context, preset *SetupPreset, mgr *config.Manager, l *logger.Logger, deps setupDeps) error {
	op := "preset-setup"
	l = l.WithComponent("setup")
	l.Info("starting non-interactive preset setup",
		slog.String(logger.KeyOp, op),
		slog.String("bridge", preset.Bridge))

	if preset.Bridge == "" {
		return errors.New("preset: bridge interface is required")
	}

	var relayCfg *config.RelayConfig
	if strings.TrimSpace(preset.VPNRelay) != "" {
		var rErr error
		relayCfg, rErr = config.ParseRelayEndpoint(preset.VPNRelay)
		if rErr != nil {
			return fmt.Errorf("preset: %w", rErr)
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

	plan := &setup.Plan{
		Bridge:           preset.Bridge,
		VPNProfile:       preset.VPNProfile,
		Relay:            relayCfg,
		ULMProviderIDs:   preset.ULMProviders,
		DisableIPv6:      disableIPv6,
		ForceDoH:         forceDoH,
		LocalDNSUpstream: preset.LocalDNSUpstream,
		DeployRuntime:    true,
		StartService:     false,
	}

	svc := setup.NewService(setup.Deps{
		ConfigMgr: mgr,
		Log:       l,
		EnvPath:   deps.envPath,
		InstallHook: func(hCtx context.Context, spec setup.HookSpec) error {
			return deps.hookInstaller(hCtx, keenetic.HookConfig{
				Bridge:   spec.Bridge,
				Port:     spec.Port,
				Mode:     spec.Mode,
				VPNIface: spec.VPNIface,
			})
		},
		DeployInit:  deps.initScriptDeploy,
		SyncBuiltin: deps.builtinDeploy,
	})
	if _, err := svc.Apply(ctx, plan); err != nil {
		l.Error("preset setup failed", logger.KeyError, err)
		return fmt.Errorf("preset: %w", err)
	}

	l.Info("preset setup completed successfully", slog.String(logger.KeyOp, op))
	return nil
}

// LoadPresetFromFile reads a JSON preset from path.
func LoadPresetFromFile(path string) (SetupPreset, error) {
	var p SetupPreset
	data, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return p, err
	}
	return p, nil
}
