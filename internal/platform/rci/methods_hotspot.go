// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci/flex"
)

// HotspotInterface decodes Keenetic's polymorphic "interface" field in show/ip/hotspot,
// which can be either a JSON object ({"id":"Bridge0","name":"Home"}) or a plain string.
type HotspotInterface struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// UnmarshalJSON accepts either a string interface ID or an object describing the bridge segment.
func (h *HotspotInterface) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var id string
		if err := json.Unmarshal(data, &id); err != nil {
			return err
		}
		h.ID = id
		return nil
	}
	type alias HotspotInterface
	var obj alias
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	*h = HotspotInterface(obj)
	return nil
}

// HotspotDevice represents a single LAN client reported by Keenetic RCI show/ip/hotspot.
type HotspotDevice struct {
	MAC        string           `json:"mac"`
	IP         string           `json:"ip"`
	Name       string           `json:"name"`
	Hostname   string           `json:"hostname"`
	Interface  HotspotInterface `json:"interface"`
	Active     flex.Bool        `json:"active"`
	Registered flex.Bool        `json:"registered"`
	RxBytes    int64            `json:"rxbytes"`
	TxBytes    int64            `json:"txbytes"`
}

// DisplayName returns the best human-readable label for the LAN client.
func (d *HotspotDevice) DisplayName() string {
	if s := strings.TrimSpace(d.Name); s != "" {
		return s
	}
	if s := strings.TrimSpace(d.Hostname); s != "" {
		return s
	}
	if s := strings.TrimSpace(d.IP); s != "" {
		return s
	}
	return d.MAC
}

type showIPHotspotResponse struct {
	Host []HotspotDevice `json:"host"`
}

// GetHotspotDevices queries Keenetic RCI show/ip/hotspot for known and active LAN devices.
func (c *Client) GetHotspotDevices(ctx context.Context) ([]HotspotDevice, error) {
	start := time.Now()
	var resp showIPHotspotResponse
	err := c.getJSON(ctx, "show/ip/hotspot", &resp)

	for i := range resp.Host {
		resp.Host[i].MAC = strings.ToLower(strings.TrimSpace(resp.Host[i].MAC))
		resp.Host[i].IP = strings.TrimSpace(resp.Host[i].IP)
	}

	c.log.Debug("retrieved hotspot devices",
		slog.String(logger.KeyOp, logger.OpRCIRequest),
		slog.Int(logger.KeyCount, len(resp.Host)),
		slog.Duration(logger.KeyTook, time.Since(start)),
		slog.Any(logger.KeyError, err))

	if err != nil {
		return nil, err
	}
	return resp.Host, nil
}
