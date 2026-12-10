// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package netstack provides a unified facade for Linux networking stack operations.
package netstack

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// LinkMonitor implements NetworkManager over Linux RTNETLINK.
type LinkMonitor struct {
	log *logger.Logger
}

// NewLinkMonitor initializes a kernel network manager.
func NewLinkMonitor(l *logger.Logger) *LinkMonitor {
	return &LinkMonitor{
		log: l.WithComponent("netstack-kernel"),
	}
}

// WaitInterface blocks until the named interface appears in the kernel.
// Subscribes to RTNETLINK before re-checking LinkByName to close the TOCTOU window.
func (m *LinkMonitor) WaitInterface(ctx context.Context, name string) error {
	start := time.Now()
	if _, err := netlink.LinkByName(name); err == nil {
		return nil
	}

	updates := make(chan netlink.LinkUpdate, 16)
	done := make(chan struct{})
	defer close(done)

	if err := netlink.LinkSubscribe(updates, done); err != nil {
		return fmt.Errorf("netlink: subscribe failed: %w", err)
	}

	if _, err := netlink.LinkByName(name); err == nil {
		return nil
	}

	for {
		select {
		case update, ok := <-updates:
			if !ok {
				return fmt.Errorf("netlink: update channel closed while waiting for %s", name)
			}
			if update.Header.Type == unix.RTM_NEWLINK && update.Attrs() != nil && update.Attrs().Name == name {
				m.log.Info("interface discovered via Netlink",
					slog.String(logger.KeyOp, logger.OpNetlinkSync),
					slog.String(logger.KeyIface, name),
					slog.Duration(logger.KeyTook, time.Since(start)))
				return nil
			}
		case <-ctx.Done():
			return fmt.Errorf("netlink: timeout waiting for %s: %w", name, ctx.Err())
		}
	}
}

// ConfigureInterface assigns an IPv4 CIDR address, sets MTU, and brings the interface UP via Netlink.
func (m *LinkMonitor) ConfigureInterface(name, cidr string, mtu int) error {
	start := time.Now()
	link, err := netlink.LinkByName(name)
	if err != nil {
		return fmt.Errorf("netlink: interface %s not found: %w", name, err)
	}

	if mtu > 0 {
		if err := netlink.LinkSetMTU(link, mtu); err != nil {
			return fmt.Errorf("netlink: set MTU %d on %s: %w", mtu, name, err)
		}
	}

	if cidr != "" {
		if !strings.Contains(cidr, "/") {
			cidr += "/32"
		}
		addr, err := netlink.ParseAddr(cidr)
		if err != nil {
			return fmt.Errorf("netlink: invalid CIDR %s: %w", cidr, err)
		}
		if err := netlink.AddrReplace(link, addr); err != nil {
			return fmt.Errorf("netlink: assign address %s on %s: %w", cidr, name, err)
		}
	}

	if err := netlink.LinkSetUp(link); err != nil {
		return fmt.Errorf("netlink: bring %s UP: %w", name, err)
	}

	m.log.Info("configured kernel interface via Netlink",
		slog.String(logger.KeyOp, logger.OpNetlinkSync),
		slog.String(logger.KeyIface, name),
		slog.Duration(logger.KeyTook, time.Since(start)))
	return nil
}

// DisableIPv6 disables IPv6 on a validated interface name via /proc/sys.
func (m *LinkMonitor) DisableIPv6(iface string) error {
	if iface == "" || iface == "." || iface == ".." || strings.Contains(iface, "..") || strings.ContainsAny(iface, "/\\\x00 ") {
		return fmt.Errorf("netstack: invalid interface name %q", iface)
	}
	start := time.Now()
	path := fmt.Sprintf("/proc/sys/net/ipv6/conf/%s/disable_ipv6", iface)
	err := os.WriteFile(path, []byte("1"), 0o644)

	m.log.Info("hardened interface IPv6 state",
		slog.String(logger.KeyOp, logger.OpCleanup),
		slog.String(logger.KeyIface, iface),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))
	return err
}
