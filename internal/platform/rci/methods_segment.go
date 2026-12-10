// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// SplitWiFiConfig holds parameters for creating an isolated Split Wi-Fi segment on Keenetic.
type SplitWiFiConfig struct {
	BridgeID   string // Optional target bridge (e.g. "Bridge2"); auto-selected if empty
	SSID       string // Wi-Fi network name (e.g. "Keenetic-Amnis")
	Password   string // WPA2-PSK passphrase (>= 8 chars)
	SubnetCIDR string // Optional custom gateway/subnet (e.g. "192.168.22.1/24")
}

// ProvisionSplitWiFiSegment creates or configures a dedicated Bridge segment, DHCP pool, NAT,
// and 2.4/5 GHz AccessPoints so split-tunneling applies exclusively to that Wi-Fi network.
func (c *Client) ProvisionSplitWiFiSegment(ctx context.Context, cfg SplitWiFiConfig) (string, error) {
	start := time.Now()
	if cfg.SSID != "" && len(cfg.Password) < 8 {
		return "", errors.New("rci: WPA2 password must be at least 8 characters")
	}

	bridgeID, bridgeNum := c.selectFreeBridge(ctx, cfg.BridgeID)
	if err := validateNDMToken("bridge", bridgeID); err != nil {
		return "", err
	}

	gwIP, _, rangeStart, rangeEnd := resolveSplitSubnet(cfg.SubnetCIDR, bridgeNum)
	poolName := fmt.Sprintf("_AMNIS_SPLIT_%d", bridgeNum)

	cmds := []string{
		"interface " + bridgeID,
		fmt.Sprintf("interface %s description Amnis-Split-Segment", bridgeID),
		fmt.Sprintf("interface %s security-level private", bridgeID),
		fmt.Sprintf("interface %s ip address %s 255.255.255.0", bridgeID, gwIP),
		fmt.Sprintf("interface %s ip dhcp client dns-routes", bridgeID),
		fmt.Sprintf("interface %s igmp downstream", bridgeID),
		fmt.Sprintf("interface %s up", bridgeID),
		"ip dhcp pool " + poolName,
		fmt.Sprintf("ip dhcp pool %s range %s %s", poolName, rangeStart, rangeEnd),
		fmt.Sprintf("ip dhcp pool %s bind %s", poolName, bridgeID),
		fmt.Sprintf("ip dhcp pool %s enable", poolName),
		"ip nat " + bridgeID,
		"no mdns reflector disable",
	}

	for _, cmd := range cmds {
		if _, err := c.ExecuteRaw(ctx, cmd); err != nil {
			return "", fmt.Errorf("rci: segment setup command %q failed: %w", cmd, err)
		}
	}
	// Best-effort: register bridge in hotspot permit policy (optional on stripped firmware).
	_, _ = c.ExecuteRaw(ctx, fmt.Sprintf("ip hotspot policy %s permit", bridgeID))

	if cfg.SSID != "" {
		if err := c.provisionAccessPoints(ctx, bridgeID, bridgeNum, cfg.SSID, cfg.Password); err != nil {
			return "", err
		}
	}

	if err := c.Save(ctx); err != nil {
		c.log.Warn("failed to persist split Wi-Fi config to flash", slog.Any(logger.KeyError, err))
	}

	c.log.Info("provisioned dedicated Split Wi-Fi segment",
		slog.String(logger.KeyOp, logger.OpRCIInterface),
		slog.String(logger.KeyIface, bridgeID),
		slog.Duration(logger.KeyTook, time.Since(start)))

	return bridgeID, nil
}

func (c *Client) selectFreeBridge(ctx context.Context, requested string) (bridgeID string, bridgeNum int) {
	if requested != "" {
		num := 2
		_, _ = fmt.Sscanf(strings.TrimPrefix(requested, "Bridge"), "%d", &num)
		return requested, num
	}

	ifaces, err := c.GetInterfaces(ctx)
	if err != nil {
		return "Bridge2", 2
	}

	used := make(map[string]bool, len(ifaces))
	for i := range ifaces {
		used[ifaces[i].ID] = true
	}

	for n := 2; n <= 9; n++ {
		candidate := fmt.Sprintf("Bridge%d", n)
		if !used[candidate] {
			return candidate, n
		}
	}
	return "Bridge2", 2
}

func resolveSplitSubnet(subnetInput string, bridgeNum int) (gwIP, subnetIP, rangeStart, rangeEnd string) {
	raw := strings.TrimSpace(subnetInput)
	if idx := strings.IndexByte(raw, '/'); idx != -1 {
		raw = raw[:idx]
	}
	if ip := net.ParseIP(raw).To4(); ip != nil {
		prefix := fmt.Sprintf("%d.%d.%d", ip[0], ip[1], ip[2])
		host := ip[3]
		if host == 0 || host == 255 {
			host = 1
		}
		return fmt.Sprintf("%s.%d", prefix, host), prefix + ".0", prefix + ".10", prefix + ".200"
	}

	subnetOctet := 20 + bridgeNum
	return fmt.Sprintf("192.168.%d.1", subnetOctet),
		fmt.Sprintf("192.168.%d.0", subnetOctet),
		fmt.Sprintf("192.168.%d.10", subnetOctet),
		fmt.Sprintf("192.168.%d.200", subnetOctet)
}

func (c *Client) provisionAccessPoints(ctx context.Context, bridgeID string, apIndex int, ssid, password string) error {
	if apIndex < 2 || apIndex > 7 {
		apIndex = 2
	}
	if managedAPs, ok := c.probeMWSWlan(ctx); ok {
		if err := c.provisionMWSWlan(ctx, bridgeID, apIndex, ssid, password, managedAPs); err == nil {
			return nil
		} else {
			c.log.Warn("mws wlan provisioning failed, falling back to legacy AccessPoint CLI",
				slog.String(logger.KeyIface, bridgeID),
				slog.Any(logger.KeyError, err))
		}
	}
	return c.provisionLegacyAccessPoints(ctx, bridgeID, apIndex, ssid, password)
}

func (c *Client) provisionLegacyAccessPoints(ctx context.Context, bridgeID string, apIndex int, ssid, password string) error {
	quotedSSID, err := quoteNDMArg("ssid", ssid)
	if err != nil {
		return err
	}
	quotedPass, err := quoteNDMArg("password", password)
	if err != nil {
		return err
	}

	configuredAny := false
	var lastErr error
	for _, master := range []string{"WifiMaster0", "WifiMaster1"} {
		ap := fmt.Sprintf("%s/AccessPoint%d", master, apIndex)
		apCmds := []string{
			fmt.Sprintf("interface %s ssid %s", ap, quotedSSID),
			fmt.Sprintf("interface %s authentication wpa-psk %s", ap, quotedPass),
			fmt.Sprintf("interface %s encryption enable", ap),
			fmt.Sprintf("interface %s encryption wpa2", ap),
			fmt.Sprintf("interface %s up", ap),
			fmt.Sprintf("interface %s include %s", bridgeID, ap),
		}
		masterOK := true
		for _, cmd := range apCmds {
			if _, cmdErr := c.ExecuteRaw(ctx, cmd); cmdErr != nil {
				lastErr = cmdErr
				masterOK = false
				break
			}
		}
		if masterOK {
			configuredAny = true
		}
	}
	if !configuredAny && lastErr != nil {
		return fmt.Errorf("rci: failed to configure Wi-Fi APs: %w", lastErr)
	}
	return nil
}
