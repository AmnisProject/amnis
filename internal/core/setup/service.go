// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package setup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// Service orchestrates validated configuration persistence and runtime activation.
type Service struct {
	deps Deps
}

// NewService constructs a setup orchestrator with safe defaults for optional callbacks.
func NewService(deps Deps) *Service {
	if deps.Log == nil {
		deps.Log = logger.NewDiscard()
	}
	deps.Log = deps.Log.WithComponent("setup")
	if deps.EnvPath == "" {
		deps.EnvPath = platform.DefaultPaths().EnvFile
	}
	if deps.WriteEnv == nil {
		deps.WriteEnv = func(path string, content []byte) error {
			return atomicfs.WriteFile(path, content, 0o644)
		}
	}
	if deps.SyncBuiltin == nil {
		deps.SyncBuiltin = func(ctx context.Context, listID string) error {
			return catalog.MustLoad().SyncBuiltin(ctx, listID, "")
		}
	}
	return &Service{deps: deps}
}

// Apply validates plan, persists amnis.json atomically, and deploys runtime hooks when requested.
func (s *Service) Apply(ctx context.Context, plan *Plan) (*Result, error) {
	if s.deps.ConfigMgr == nil {
		return nil, errors.New("setup: config manager is required")
	}
	if err := ValidatePlan(plan); err != nil {
		return nil, err
	}

	cat := catalog.MustLoad()
	providers := resolveCatalogProviders(cat, plan.ULMProviderIDs)
	normBridge := ""
	if strings.TrimSpace(plan.Bridge) != "" {
		normBridge = NormalizeBridgeName(plan.Bridge)
	}
	vpnIface := InferSystemTunnelIface(plan.VPNProfile)
	listenPort := config.DefaultListenPort
	webuiEnabled := false

	err := s.deps.ConfigMgr.Update(func(cfg *config.AmnisConfig) error {
		cfg.ULM.Providers = providers

		if strings.TrimSpace(plan.VPNProfile) != "" {
			var relayCopy *config.RelayConfig
			if plan.Relay != nil {
				cp := *plan.Relay
				relayCopy = &cp
			}
			cfg.Connections = []config.ActiveConnection{
				{
					ID:        "default",
					Profile:   strings.TrimSpace(plan.VPNProfile),
					Interface: vpnIface,
					Enabled:   true,
					RouteID:   1,
					Relay:     relayCopy,
				},
			}
		}

		if normBridge != "" {
			cfg.Network.AnchorInterface = normBridge
		}
		cfg.Network.DisableIPv6 = plan.DisableIPv6
		cfg.DNS.ForceDoH = plan.ForceDoH
		cfg.DNS.LocalUpstream = strings.TrimSpace(plan.LocalDNSUpstream)
		if plan.ForceDoH && len(cfg.DNS.Upstreams) == 0 {
			cfg.DNS.Upstreams = config.DefaultDoHUpstreams()
		}
		cfg.DNS.Mode = config.DefaultDNSMode
		if cfg.DNS.ListenPort > 0 {
			listenPort = cfg.DNS.ListenPort
		}
		if plan.WebUI != nil {
			cfg.WebUI = *plan.WebUI
		}
		webuiEnabled = cfg.WebUI.Enabled
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("setup: config update failed: %w", err)
	}

	if plan.DeployRuntime {
		if err := s.deployRuntime(ctx, cat, plan, normBridge, listenPort, vpnIface); err != nil {
			return nil, err
		}
	}

	s.deps.Log.Info("setup plan applied",
		slog.String(logger.KeyOp, "setup-apply"),
		slog.String(logger.KeyBridge, normBridge),
		slog.Int(logger.KeyCount, len(providers)))

	return &Result{
		Bridge:       normBridge,
		VPNProfile:   strings.TrimSpace(plan.VPNProfile),
		VPNIface:     vpnIface,
		ListenPort:   listenPort,
		ActiveLists:  len(providers),
		WebUIEnabled: webuiEnabled,
	}, nil
}

func (s *Service) deployRuntime(
	ctx context.Context,
	cat *catalog.Catalog,
	plan *Plan,
	normBridge string,
	listenPort int,
	vpnIface string,
) error {
	if s.deps.InstallHook != nil {
		spec := HookSpec{
			Bridge:   normBridge,
			Port:     listenPort,
			Mode:     config.DefaultDNSMode,
			VPNIface: vpnIface,
		}
		if err := s.deps.InstallHook(ctx, spec); err != nil {
			return fmt.Errorf("setup: hook installation failed: %w", err)
		}
	}
	if s.deps.DeployInit != nil {
		if err := s.deps.DeployInit(ctx); err != nil {
			return fmt.Errorf("setup: init script deployment failed: %w", err)
		}
	}
	if s.deps.SyncBuiltin != nil {
		for _, id := range plan.ULMProviderIDs {
			entry, ok := cat.ByID(id)
			if !ok || entry.Kind != catalog.KindBuiltin {
				continue
			}
			if err := s.deps.SyncBuiltin(ctx, entry.ID); err != nil {
				return fmt.Errorf("setup: built-in %s list deployment failed: %w", entry.ID, err)
			}
		}
	}
	if s.deps.EnvPath != "" && s.deps.WriteEnv != nil {
		if err := s.deps.WriteEnv(s.deps.EnvPath, []byte("AMNIS_MODE=standalone\n")); err != nil {
			return fmt.Errorf("setup: write amnis.env failed: %w", err)
		}
	}
	if plan.StartService && s.deps.StartService != nil {
		if err := s.deps.StartService(ctx); err != nil {
			return fmt.Errorf("setup: start service failed: %w", err)
		}
	}
	return nil
}

// StartService invokes the platform service start/restart hook after setup configuration is persisted.
func (s *Service) StartService(ctx context.Context) error {
	if s == nil || s.deps.StartService == nil {
		return nil
	}
	return s.deps.StartService(ctx)
}

func resolveCatalogProviders(cat *catalog.Catalog, ids []string) []config.ProviderConfig {
	seen := make(map[string]struct{}, len(ids))
	providers := make([]config.ProviderConfig, 0, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			continue
		}
		entry, ok := cat.ByID(id)
		if !ok {
			continue
		}
		seen[id] = struct{}{}
		providers = append(providers, config.ProviderConfig{
			ID:      entry.ID,
			Name:    entry.Name,
			URL:     entry.EffectiveSource(),
			RouteID: entry.RouteID,
		})
	}
	return providers
}
