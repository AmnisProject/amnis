// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"encoding/json"
	"strings"

	"github.com/AmnisProject/amnis/internal/platform/rci/flex"
)

// RunningInterfaceConfig decodes the persisted NDM configuration from GET /rci/show/rc/interface/<name>.
type RunningInterfaceConfig struct {
	Description string                  `json:"description,omitempty"`
	Up          bool                    `json:"up,omitempty"`
	IP          *RunningInterfaceIPConf `json:"ip,omitempty"`
	Wireguard   *WGConfig               `json:"wireguard,omitempty"`
}

// RunningInterfaceIPConf tolerates KeeneticOS polymorphic ip.address (object or slice) and ip.mtu.
type RunningInterfaceIPConf struct {
	MTU     flex.String     `json:"mtu,omitempty"`
	Address json.RawMessage `json:"address,omitempty"`
}

// PrimaryAddress extracts the first configured IPv4 address from polymorphic running-config JSON.
func (c *RunningInterfaceIPConf) PrimaryAddress() string {
	if c == nil || len(c.Address) == 0 {
		return ""
	}
	var single InterfaceAddrEntry
	if err := json.Unmarshal(c.Address, &single); err == nil && strings.TrimSpace(single.Address) != "" {
		return strings.TrimSpace(single.Address)
	}
	var many []InterfaceAddrEntry
	if err := json.Unmarshal(c.Address, &many); err == nil {
		for _, a := range many {
			if addr := strings.TrimSpace(a.Address); addr != "" {
				return addr
			}
		}
	}
	return ""
}
