// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

type rciHotspotSource struct{ client rci.KeeneticClient }

func (s rciHotspotSource) ListHotspotHosts(ctx context.Context) ([]devices.HotspotHost, error) {
	if s.client == nil {
		return nil, nil
	}
	raw, err := s.client.GetHotspotDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]devices.HotspotHost, 0, len(raw))
	for i := range raw {
		h := &raw[i]
		out = append(out, devices.HotspotHost{
			MAC: h.MAC, IP: h.IP, Name: h.Name, Hostname: h.Hostname,
			Interface: h.Interface.ID, Active: h.Active.Value(),
			RxBytes: h.RxBytes, TxBytes: h.TxBytes,
		})
	}
	return out, nil
}

func newDeviceTracker(client rci.KeeneticClient, netMgr netstack.Manager, l *logger.Logger) *devices.Tracker {
	return devices.NewTracker(rciHotspotSource{client: client}, cli.NetstackDeviceApplier{NetMgr: netMgr}, l)
}

func runDevices(ctx context.Context, args []string, cfg *config.AmnisConfig, mgr *config.Manager, client rci.KeeneticClient, netMgr netstack.Manager, l *logger.Logger) error {
	return cli.RunDevices(ctx, args, cfg, mgr, rciHotspotSource{client: client}, netMgr, resolvePIDFile(), l)
}
