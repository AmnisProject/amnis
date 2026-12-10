// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// ConfigureDoH idempotently sets global Keenetic DoH upstreams.
func (c *Client) ConfigureDoH(ctx context.Context, urls []string) error {
	start := time.Now()

	if _, err := c.ExecuteRaw(ctx, "no dns-proxy https upstream"); err != nil {
		c.log.Warn("failed to clear DoH upstreams", slog.Any(logger.KeyError, err))
	}

	var lastErr error
	for _, u := range urls {
		if err := validateNDMToken("doh-url", u); err != nil {
			return err
		}
		if _, err := c.ExecuteRaw(ctx, "dns-proxy https upstream "+u); err != nil {
			lastErr = err
		}
	}

	c.log.Info("configured DoH upstreams",
		slog.String(logger.KeyOp, logger.OpRCIDNS),
		slog.Int(logger.KeyCount, len(urls)),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, lastErr))

	return lastErr
}

// MuteInterfaceDNS disables ISP/DHCP DNS servers on an interface (KeeneticOS 4 & 5+).
func (c *Client) MuteInterfaceDNS(ctx context.Context, iface string) error {
	if err := validateNDMToken("iface", iface); err != nil {
		return err
	}
	start := time.Now()
	_, err := c.ExecuteRaw(ctx, fmt.Sprintf("interface %s ip no name-servers", iface))
	if err != nil {
		_, err = c.ExecuteRaw(ctx, fmt.Sprintf("interface %s no ip name-servers", iface))
	}
	if isIgnorableNDMCLIErr(err) {
		err = nil
	}

	c.log.Info("muted interface DNS",
		slog.String(logger.KeyOp, logger.OpRCIDNS),
		slog.String(logger.KeyIface, iface),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))

	return err
}

// RestoreInterfaceDNS re-applies DNS name-servers to an interface during uninstall.
func (c *Client) RestoreInterfaceDNS(ctx context.Context, iface string, servers []string) error {
	if err := validateNDMToken("iface", iface); err != nil {
		return err
	}
	start := time.Now()
	_, _ = c.ExecuteRaw(ctx, fmt.Sprintf("interface %s ip name-servers", iface))
	var lastErr error
	for _, srv := range servers {
		if err := validateNDMToken("dns-server", srv); err != nil {
			return err
		}
		if _, err := c.ExecuteRaw(ctx, fmt.Sprintf("interface %s ip name-server %s", iface, srv)); err != nil {
			lastErr = err
		}
	}

	c.log.Info("restored interface DNS",
		slog.String(logger.KeyOp, logger.OpRCIDNS),
		slog.String(logger.KeyIface, iface),
		slog.Int(logger.KeyCount, len(servers)),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, lastErr))
	return lastErr
}

// SetDNSOverride toggles the opkg/dns-override flag.
func (c *Client) SetDNSOverride(ctx context.Context, enabled bool) error {
	start := time.Now()
	payload := map[string]bool{"dns-override": enabled}
	err := c.postJSON(ctx, "opkg/dns-override", payload)

	c.log.Info("toggled DNS override",
		slog.String(logger.KeyOp, logger.OpRCIDNS),
		slog.Bool(logger.KeyEnabled, enabled),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))
	return err
}

// DisableIPv6 disables IPv6 processing for a specific interface in NDM.
func (c *Client) DisableIPv6(ctx context.Context, iface string) error {
	if err := validateNDMToken("iface", iface); err != nil {
		return err
	}
	start := time.Now()
	_, err := c.ExecuteRaw(ctx, fmt.Sprintf("interface %s no ipv6cp", iface))
	if isIgnorableNDMCLIErr(err) {
		err = nil
	}

	c.log.Info("disabled interface IPv6 via RCI",
		slog.String(logger.KeyOp, logger.OpRCIDNS),
		slog.String(logger.KeyIface, iface),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))
	return err
}

// SetIPv6State toggles global IPv6 across KeeneticOS NDM and Linux /proc/sys sysctl.
func (c *Client) SetIPv6State(ctx context.Context, enabled bool) error {
	start := time.Now()
	val := "1"
	ndmCmd := "no ipv6 subnet Default"
	if enabled {
		val = "0"
		ndmCmd = "ipv6 subnet Default"
	}

	_, cliErr := c.ExecuteRaw(ctx, ndmCmd)
	sysErr1 := writeProcSys("/proc/sys/net/ipv6/conf/all/disable_ipv6", val)
	sysErr2 := writeProcSys("/proc/sys/net/ipv6/conf/default/disable_ipv6", val)
	rciErr := c.postJSON(ctx, "ipv6", map[string]bool{"enabled": enabled})

	// Succeed if at least one mechanism (NDM CLI, RCI JSON, or kernel sysctl) applied cleanly.
	var finalErr error
	if cliErr != nil && rciErr != nil && (sysErr1 != nil || sysErr2 != nil) {
		finalErr = errors.Join(cliErr, rciErr, sysErr1, sysErr2)
	}

	c.log.Info("updated global IPv6 state",
		slog.String(logger.KeyOp, logger.OpRCIDNS),
		slog.Bool(logger.KeyEnabled, enabled),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, finalErr))
	return finalErr
}

var writeProcSys = func(path, val string) error {
	return os.WriteFile(path, []byte(val), 0o644)
}

func isIgnorableNDMCLIErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "invalid interface") ||
		strings.Contains(msg, "no such command") ||
		strings.Contains(msg, "argument parse error") ||
		strings.Contains(msg, "exit status 12")
}
