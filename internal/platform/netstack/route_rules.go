// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// AddRule idempotently inserts a PBR ip rule into the kernel routing policy database.
func (m *LinkMonitor) AddRule(cfg RuleConfig) error {
	start := time.Now()
	rule := buildNetlinkRule(cfg)

	existing, err := netlink.RuleList(netlink.FAMILY_V4)
	if err != nil {
		return fmt.Errorf("netlink: list rules before add: %w", err)
	}
	for i := range existing {
		if existing[i].Mark == rule.Mark &&
			existing[i].Table == rule.Table &&
			existing[i].Priority == rule.Priority &&
			ruleMasksEqual(existing[i].Mask, rule.Mask) {
			return nil
		}
	}

	err = netlink.RuleAdd(rule)
	m.log.Info("added kernel routing rule",
		slog.String(logger.KeyOp, logger.OpNetlinkSync),
		slog.Int(logger.KeyMark, int(cfg.Mark)),
		slog.Int(logger.KeyTable, cfg.Table),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))
	return err
}

func ruleMasksEqual(a, b *uint32) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// DeleteRule removes a PBR ip rule from the kernel (ignores ENOENT).
func (m *LinkMonitor) DeleteRule(cfg RuleConfig) error {
	err := netlink.RuleDel(buildNetlinkRule(cfg))
	if errors.Is(err, syscall.ENOENT) {
		return nil
	}
	return err
}

func buildNetlinkRule(cfg RuleConfig) *netlink.Rule {
	rule := netlink.NewRule()
	rule.Mark = cfg.Mark
	if cfg.Mask != 0 {
		mask := cfg.Mask
		rule.Mask = &mask
	}
	rule.Table = cfg.Table
	rule.Priority = cfg.Priority
	if cfg.Type > 0 && cfg.Type <= math.MaxUint8 {
		rule.Type = uint8(cfg.Type)
	}
	return rule
}

// ListRules retrieves all IPv4 routing rules from the kernel.
func (m *LinkMonitor) ListRules() ([]RuleConfig, error) {
	rules, err := netlink.RuleList(netlink.FAMILY_V4)
	if err != nil {
		return nil, fmt.Errorf("netlink: list rules: %w", err)
	}

	configs := make([]RuleConfig, 0, len(rules))
	for i := range rules {
		var mask uint32
		if rules[i].Mask != nil {
			mask = *rules[i].Mask
		}
		configs = append(configs, RuleConfig{
			Mark:     rules[i].Mark,
			Mask:     mask,
			Table:    rules[i].Table,
			Priority: rules[i].Priority,
			Type:     int(rules[i].Type),
		})
	}
	return configs, nil
}

// AddRoute replaces/adds a static route (unicast, prohibit, or blackhole) in the target table.
func (m *LinkMonitor) AddRoute(cfg RouteConfig) error {
	start := time.Now()
	route, err := buildNetlinkRoute(cfg)
	if err != nil {
		return err
	}

	err = netlink.RouteReplace(route)
	m.log.Info("added kernel route",
		slog.String(logger.KeyOp, logger.OpNetlinkSync),
		slog.String(logger.KeyIface, cfg.IfaceName),
		slog.Int(logger.KeyTable, cfg.Table),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))
	return err
}

// DeleteRoute removes a static route (including PROHIBIT / BLACKHOLE routes without an interface).
func (m *LinkMonitor) DeleteRoute(cfg RouteConfig) error {
	route, err := buildNetlinkRoute(cfg)
	if err != nil {
		return err
	}
	err = netlink.RouteDel(route)
	if errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.ENOENT) {
		return nil
	}
	return err
}

func buildNetlinkRoute(cfg RouteConfig) (*netlink.Route, error) {
	route := &netlink.Route{
		Table:    cfg.Table,
		Priority: cfg.Metric,
		Scope:    netlink.SCOPE_LINK,
	}

	if cfg.Default {
		route.Dst = &net.IPNet{
			IP:   net.IPv4zero,
			Mask: net.CIDRMask(0, 32),
		}
	}

	switch cfg.Type {
	case RouteProhibit:
		route.Type = unix.RTN_PROHIBIT
		route.Scope = netlink.SCOPE_NOWHERE
	case RouteBlackhole:
		route.Type = unix.RTN_BLACKHOLE
		route.Scope = netlink.SCOPE_NOWHERE
	default:
		if cfg.IfaceName != "" {
			link, err := netlink.LinkByName(cfg.IfaceName)
			if err != nil {
				return nil, fmt.Errorf("netlink: link %s not found: %w", cfg.IfaceName, err)
			}
			route.LinkIndex = link.Attrs().Index
		}
	}
	return route, nil
}
