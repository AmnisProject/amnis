// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"errors"
	"fmt"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

// EffectiveTransportConfig returns a transport configuration with an active
// relay endpoint applied without mutating the original parsed profile.
func EffectiveTransportConfig(cfg *parsers.TransportConfig, relay *config.RelayConfig) (*parsers.TransportConfig, error) {
	if cfg == nil {
		return nil, errors.New("vpn: transport config is nil")
	}
	if relay == nil || !relay.Enabled {
		return cfg, nil
	}
	if err := relay.Validate(); err != nil {
		return nil, err
	}
	cp := *cfg
	cp.Endpoint = relay.Endpoint()
	return &cp, nil
}

// FormatConnectionPath returns a concise human-readable routing summary for CLI and diagnostics.
func FormatConnectionPath(originEndpoint string, relay *config.RelayConfig) string {
	if relay == nil || relay.Endpoint() == "" {
		return originEndpoint
	}
	if relay.Enabled {
		if originEndpoint == "" {
			return "relay " + relay.Endpoint()
		}
		return fmt.Sprintf("relay %s -> %s", relay.Endpoint(), originEndpoint)
	}
	return originEndpoint + " (relay off)"
}
