// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"context"
	"log/slog"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// GetVersion returns hardware and KeeneticOS identity.
func (c *Client) GetVersion(ctx context.Context) (*ShowVersionResponse, error) {
	start := time.Now()
	var resp ShowVersionResponse
	err := c.getJSON(ctx, "show/version", &resp)

	c.log.Debug("retrieved system version",
		slog.String(logger.KeyOp, logger.OpRCIRequest),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))

	return &resp, err
}

// Save persists NDM configuration to flash memory via POST (with ndmc fallback).
func (c *Client) Save(ctx context.Context) error {
	start := time.Now()
	err := c.postJSON(ctx, "system/configuration/save", map[string]any{})
	if err != nil {
		if _, cliErr := c.ExecuteRaw(ctx, "system configuration save"); cliErr == nil {
			err = nil
		}
	}

	c.log.Info("persisted configuration to flash",
		slog.String(logger.KeyOp, logger.OpRCISave),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))

	return err
}
