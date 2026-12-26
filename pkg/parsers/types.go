// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package parsers

import (
	"fmt"
	"strconv"
)

// Protocol defines the VPN transport protocol.
type Protocol string

// ProtoAWG is AmneziaWG 3.1+ Mode A (the sole supported transport protocol).
const ProtoAWG Protocol = "awg"

// TransportConfig is the parsed, validated representation of an AmneziaWG 3.1+ Mode A profile.
type TransportConfig struct {
	Protocol  Protocol
	Name      string
	Endpoint  string
	RelayHost string
	RelayPort uint16
	DNS       []string

	// Auth holds cryptographic peer keys: PrivateKey, PublicKey, PresharedKey.
	Auth map[string]string

	// Obfs holds AmneziaWG 3.1+ Mode A obfuscation and timing parameters
	// (string values or []string{"min", "max"} range pairs).
	Obfs map[string]any

	// Routing & interface settings.
	Address                []string
	AllowedIPs             []string
	MTU                    int
	PersistentKeepalive    int
	PersistentKeepaliveMax int
	Raw                    []byte
}

// KeepaliveString formats PersistentKeepalive as "N" or "min-max" (AWG 3.1+),
// returning "" when keepalive is disabled.
func (c *TransportConfig) KeepaliveString() string {
	if c == nil || c.PersistentKeepalive <= 0 {
		return ""
	}
	if c.PersistentKeepaliveMax > c.PersistentKeepalive {
		return fmt.Sprintf("%d-%d", c.PersistentKeepalive, c.PersistentKeepaliveMax)
	}
	return strconv.Itoa(c.PersistentKeepalive)
}

// NewTransportConfig initializes a TransportConfig with non-nil maps.
func NewTransportConfig() *TransportConfig {
	return &TransportConfig{
		Protocol: ProtoAWG,
		Auth:     make(map[string]string),
		Obfs:     make(map[string]any),
	}
}
