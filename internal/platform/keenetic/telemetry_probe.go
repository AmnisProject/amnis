// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keenetic

import (
	"context"
	"fmt"

	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

// NewRCITunnelProbe adapts a Keenetic RCI client into a platform-neutral telemetry.TunnelProbe.
func NewRCITunnelProbe(client rci.KeeneticClient) telemetry.TunnelProbe {
	if client == nil {
		return nil
	}
	return func(ctx context.Context) (telemetry.VPNTunnelState, bool) {
		ifaces, err := client.GetInterfaceSnapshot(ctx)
		if err != nil {
			return telemetry.VPNTunnelState{}, false
		}
		return pickActiveRCITunnel(ifaces), true
	}
}

func pickActiveRCITunnel(ifaces []rci.InterfaceStatus) telemetry.VPNTunnelState {
	for i := range ifaces {
		iface := &ifaces[i]
		if iface.Type != "Wireguard" {
			continue
		}
		if !iface.Link.Value() || !iface.Connected.Value() {
			continue
		}
		if iface.Wireguard == nil || len(iface.Wireguard.Peer) == 0 {
			continue
		}
		peer := &iface.Wireguard.Peer[0]
		var rx, tx uint64
		if peer.RXBytes > 0 {
			rx = uint64(peer.RXBytes)
		}
		if peer.TXBytes > 0 {
			tx = uint64(peer.TXBytes)
		}
		return telemetry.VPNTunnelState{
			Active:       true,
			Protocol:     "AmneziaWG",
			Endpoint:     peer.RemoteAddress,
			Iface:        fmt.Sprintf("nwg%d", iface.Index),
			HandshakeAge: telemetry.NormalizeHandshakeAge(peer.LastHandshake),
			RxBytes:      rx,
			TxBytes:      tx,
		}
	}
	return telemetry.VPNTunnelState{}
}
