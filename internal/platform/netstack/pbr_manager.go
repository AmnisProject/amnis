// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// PBRManagerImpl orchestrates Ironclad policy-based routing rules, kill-switch routes, and firewall mangle rules
// across one or more logical routing tables (RouteID 1..16).
type PBRManagerImpl struct {
	mu       sync.RWMutex
	log      *logger.Logger
	net      NetworkManager
	firewall FirewallManager
	active   map[int]PBRConfig
}

// NewPBRManager initializes a routing policy orchestrator.
func NewPBRManager(l *logger.Logger, netMgr NetworkManager, fw FirewallManager) *PBRManagerImpl {
	return &PBRManagerImpl{
		log:      l.WithComponent("pbr-orchestrator"),
		net:      netMgr,
		firewall: fw,
		active:   make(map[int]PBRConfig),
	}
}

func normalizePBRConfig(cfg PBRConfig) PBRConfig {
	if cfg.TableID == 0 {
		cfg.TableID = config.DefaultTableID
	}
	if cfg.Fwmark == 0 {
		cfg.Fwmark = config.DefaultFwmark
	}
	if cfg.Priority == 0 {
		cfg.Priority = config.DefaultPBRPriority
	}
	if cfg.IPSetName == "" {
		cfg.IPSetName = config.DefaultIPSetName
	}
	return cfg
}

// Apply idempotently configures ip rule, primary default route, prohibit kill-switch, and mangle rules.
func (m *PBRManagerImpl) Apply(ctx context.Context, cfg PBRConfig) error {
	start := time.Now()
	cfg = normalizePBRConfig(cfg)

	m.log.Info("applying ironclad routing policy",
		slog.String(logger.KeyOp, logger.OpPBRApply),
		slog.String(logger.KeyIface, cfg.Interface),
		slog.Int(logger.KeyTable, cfg.TableID))

	// 1. Add Routing Rule (fwmark/0xff -> table)
	ruleCfg := RuleConfig{
		Mark:     cfg.Fwmark,
		Mask:     0xff,
		Table:    cfg.TableID,
		Priority: cfg.Priority,
	}
	if err := m.net.AddRule(ruleCfg); err != nil {
		return fmt.Errorf("pbr: apply rule: %w", err)
	}

	// 2. Add Primary Default Route in table
	routeCfg := RouteConfig{
		IfaceName: cfg.Interface,
		Table:     cfg.TableID,
		Default:   true,
		Type:      RouteUnicast,
		Metric:    1,
	}
	if err := m.net.AddRoute(routeCfg); err != nil {
		return fmt.Errorf("pbr: apply primary route: %w", err)
	}

	// 3. Add Kill-switch (Prohibit) fallback route
	killCfg := RouteConfig{
		Table:   cfg.TableID,
		Default: true,
		Type:    RouteProhibit,
		Metric:  100,
	}
	if err := m.net.AddRoute(killCfg); err != nil {
		m.log.Warn("failed to apply ironclad kill-switch route",
			slog.String(logger.KeyOp, logger.OpPBRApply),
			slog.Any(logger.KeyError, err))
	}

	// 4. Setup Firewall Mangle rules (CONNMARK for PPE compatibility)
	if err := m.firewall.ApplyMangleRules(ctx, cfg.Fwmark, cfg.IPSetName); err != nil {
		return fmt.Errorf("pbr: apply firewall mangle rules: %w", err)
	}

	m.mu.Lock()
	if m.active == nil {
		m.active = make(map[int]PBRConfig)
	}
	m.active[cfg.TableID] = cfg
	m.mu.Unlock()

	m.log.Info("pbr infrastructure ready with kill-switch and connmark",
		slog.String(logger.KeyOp, logger.OpPBRApply),
		slog.Duration(logger.KeyTook, time.Since(start)))

	return nil
}

// Cleanup removes PBR rules, primary/kill-switch routes across all active tables, and firewall mangle chains.
func (m *PBRManagerImpl) Cleanup(ctx context.Context) error {
	start := time.Now()

	m.mu.Lock()
	configs := make([]PBRConfig, 0, len(m.active))
	for _, cfg := range m.active {
		configs = append(configs, normalizePBRConfig(cfg))
	}
	m.active = make(map[int]PBRConfig)
	m.mu.Unlock()

	if len(configs) == 0 {
		configs = append(configs, normalizePBRConfig(PBRConfig{}))
	}

	var errRule error
	for _, cfg := range configs {
		if cfg.Interface != "" {
			_ = m.net.DeleteRoute(RouteConfig{
				IfaceName: cfg.Interface,
				Table:     cfg.TableID,
				Default:   true,
				Type:      RouteUnicast,
				Metric:    1,
			})
		}
		_ = m.net.DeleteRoute(RouteConfig{
			Table:   cfg.TableID,
			Default: true,
			Type:    RouteProhibit,
			Metric:  100,
		})
		if err := m.net.DeleteRule(RuleConfig{
			Mark:     cfg.Fwmark,
			Mask:     0xff,
			Table:    cfg.TableID,
			Priority: cfg.Priority,
		}); err != nil && errRule == nil {
			errRule = err
		}
	}
	errFW := m.firewall.Cleanup(ctx)

	var finalErr error
	if errRule != nil {
		finalErr = errRule
	} else if errFW != nil {
		finalErr = errFW
	}

	m.log.Warn("pbr cleanup executed",
		slog.String(logger.KeyOp, logger.OpPBRCleanup),
		slog.Int(logger.KeyCount, len(configs)),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, finalErr))

	return finalErr
}

// Status returns the live health of all active PBR routing tables.
func (m *PBRManagerImpl) Status(_ context.Context) (PBRStatus, error) {
	m.mu.RLock()
	configs := make([]PBRConfig, 0, len(m.active))
	for _, cfg := range m.active {
		configs = append(configs, normalizePBRConfig(cfg))
	}
	m.mu.RUnlock()

	if len(configs) == 0 {
		configs = append(configs, normalizePBRConfig(PBRConfig{}))
	}

	rules, err := m.net.ListRules()
	if err != nil {
		return PBRStatus{}, fmt.Errorf("pbr: list rules: %w", err)
	}

	ruleCountByTable := make(map[int]int, len(configs))
	for i := range rules {
		ruleCountByTable[rules[i].Table]++
	}

	allActive := true
	totalRules := 0
	primary := configs[0]
	for _, cfg := range configs {
		if cfg.TableID == config.DefaultTableID {
			primary = cfg
		}
		n := ruleCountByTable[cfg.TableID]
		totalRules += n
		if n == 0 {
			allActive = false
		}
	}

	return PBRStatus{
		IsActive:   allActive && totalRules > 0,
		TableID:    primary.TableID,
		Fwmark:     primary.Fwmark,
		Interface:  primary.Interface,
		RulesCount: totalRules,
	}, nil
}
