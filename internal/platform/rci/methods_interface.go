// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"context"
	"log/slog"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci/flex"
)

// GetInterfaces returns network interfaces and their statuses.
func (c *Client) GetInterfaces(ctx context.Context) ([]InterfaceStatus, error) {
	start := time.Now()
	var resp flex.MapOrSlice[InterfaceStatus]
	err := c.getJSON(ctx, "show/interface", &resp)

	c.log.Debug("retrieved interface list",
		slog.String(logger.KeyOp, logger.OpRCIInterface),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))

	return []InterfaceStatus(resp), err
}

// GetInterfaceSnapshot returns detailed network interface statuses (details=yes).
func (c *Client) GetInterfaceSnapshot(ctx context.Context) ([]InterfaceStatus, error) {
	start := time.Now()
	var resp flex.MapOrSlice[InterfaceStatus]
	err := c.getJSON(ctx, "show/interface?details=yes", &resp)

	c.log.Debug("retrieved detailed interface snapshot",
		slog.String(logger.KeyOp, logger.OpRCIInterface),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))

	return []InterfaceStatus(resp), err
}

// GetPolicies retrieves all IP Policy (PBR) tables.
func (c *Client) GetPolicies(ctx context.Context) ([]IPPolicyStatus, error) {
	start := time.Now()
	var resp flex.MapOrSlice[IPPolicyStatus]
	err := c.getJSON(ctx, "show/ip/policy", &resp)

	c.log.Debug("retrieved PBR policies",
		slog.String(logger.KeyOp, logger.OpRCIInterface),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))

	return []IPPolicyStatus(resp), err
}

// EnsureInterface idempotently creates or updates a Keenetic network interface.
func (c *Client) EnsureInterface(ctx context.Context, cfg InterfaceConfig) error {
	start := time.Now()
	err := c.postJSON(ctx, "interface", cfg)

	c.log.Info("ensured interface configuration",
		slog.String(logger.KeyOp, logger.OpRCIInterface),
		slog.String(logger.KeyIface, cfg.Name),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))

	return err
}

// GetInterfaceConfig reads the persisted running-config object for a single interface via show/rc/interface/<name>.
func (c *Client) GetInterfaceConfig(ctx context.Context, name string) (*RunningInterfaceConfig, error) {
	if err := validateNDMToken("iface", name); err != nil {
		return nil, err
	}
	var cfg RunningInterfaceConfig
	if err := c.getJSON(ctx, "show/rc/interface/"+name, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// DeleteInterface removes a network interface from NDM configuration.
func (c *Client) DeleteInterface(ctx context.Context, name string) error {
	if err := validateNDMToken("iface", name); err != nil {
		return err
	}
	start := time.Now()
	_, err := c.ExecuteRaw(ctx, "no interface "+name)

	c.log.Warn("deleted network interface",
		slog.String(logger.KeyOp, logger.OpRCIInterface),
		slog.String(logger.KeyIface, name),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))

	return err
}
