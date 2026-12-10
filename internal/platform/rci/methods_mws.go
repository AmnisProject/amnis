// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func (c *Client) probeMWSWlan(ctx context.Context) (managedAPs map[string]bool, supported bool) {
	var raw map[string]struct {
		Band map[string]struct {
			AccessPoint map[string]any `json:"access-point"`
		} `json:"band"`
	}
	if err := c.getJSON(ctx, "show/mws/wlan", &raw); err != nil {
		return nil, false
	}
	managedAPs = make(map[string]bool)
	for _, entry := range raw {
		for _, b := range entry.Band {
			for apID := range b.AccessPoint {
				managedAPs[apID] = true
			}
		}
	}
	return managedAPs, true
}

func (c *Client) provisionMWSWlan(
	ctx context.Context,
	bridgeID string,
	apIndex int,
	ssid, password string,
	managedAPs map[string]bool,
) error {
	// Detach any legacy manually-provisioned AccessPoints on this bridge so MWS does not broadcast duplicates.
	for _, master := range []string{"WifiMaster0", "WifiMaster1"} {
		ap := fmt.Sprintf("%s/AccessPoint%d", master, apIndex)
		if !managedAPs[ap] {
			_, _ = c.ExecuteRaw(ctx, fmt.Sprintf("interface %s no include %s", bridgeID, ap))
			_, _ = c.ExecuteRaw(ctx, fmt.Sprintf("interface %s down", ap))
		}
	}

	wlanID := "Amnis"
	if apIndex > 2 {
		wlanID = fmt.Sprintf("Amnis%d", apIndex)
	}
	bands := c.detectWiFiBands(ctx)
	payload := map[string]any{
		"id":         wlanID,
		"band":       bands,
		"bind":       map[string]any{"interface": bridgeID},
		"ssid":       map[string]any{"name": ssid, "hide": false},
		"encryption": "wpa2",
		"wpa":        map[string]any{"psk": password},
		"rrm":        map[string]any{"enable": true},
		"enable":     true,
	}
	if len(bands) > 1 {
		payload["band-steering"] = map[string]any{"enable": true}
	}
	if err := c.postJSON(ctx, "mws/wlan", payload); err != nil {
		return fmt.Errorf("rci: mws wlan %s setup failed: %w", wlanID, err)
	}
	c.log.Info("provisioned Split Wi-Fi via mws wlan (Web UI visible)",
		slog.String(logger.KeyOp, logger.OpRCIInterface),
		slog.String(logger.KeyIface, bridgeID),
		slog.String("wlan_id", wlanID))
	return nil
}

func (c *Client) detectWiFiBands(ctx context.Context) []string {
	ifaces, err := c.GetInterfaces(ctx)
	if err != nil {
		return []string{"0", "1"}
	}
	has := make(map[string]bool, len(ifaces))
	for i := range ifaces {
		has[ifaces[i].ID] = true
	}
	bands := make([]string, 0, 2)
	if has["WifiMaster0"] {
		bands = append(bands, "0")
	}
	if has["WifiMaster1"] {
		bands = append(bands, "1")
	}
	if len(bands) == 0 {
		return []string{"0", "1"}
	}
	return bands
}
