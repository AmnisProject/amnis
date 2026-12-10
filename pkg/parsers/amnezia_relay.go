// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package parsers

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// extractCascadeRelay reads optional AmneziaVPN 5.1.1.10+ cascade relay fields
// from the container or last_config JSON maps without mutating the origin Endpoint.
func extractCascadeRelay(cfg *TransportConfig, sources ...map[string]any) error {
	var rawHost string
	var rawPort any

	for _, src := range sources {
		if src == nil {
			continue
		}
		if rawHost == "" {
			for _, k := range []string{"cascade_endpoint", "cascade_host", "relay_endpoint", "relay_host"} {
				if v, ok := src[k].(string); ok && strings.TrimSpace(v) != "" {
					rawHost = strings.TrimSpace(v)
					break
				}
			}
		}
		if rawPort == nil {
			for _, k := range []string{"cascade_port", "relay_port"} {
				if v, ok := src[k]; ok && v != nil {
					if s, isStr := v.(string); isStr && strings.TrimSpace(s) == "" {
						continue
					}
					rawPort = v
					break
				}
			}
		}
	}

	if rawHost == "" && rawPort == nil {
		return nil
	}

	host := rawHost
	portStr := ""
	if h, p, err := net.SplitHostPort(rawHost); err == nil {
		host = strings.TrimSpace(h)
		portStr = strings.TrimSpace(p)
	}

	if portStr == "" && rawPort != nil {
		var err error
		portStr, err = formatPort(rawPort)
		if err != nil {
			return fmt.Errorf("invalid cascade relay port: %w", err)
		}
	}

	if host == "" || strings.ContainsAny(host, " \t\r\n/\\") {
		return fmt.Errorf("invalid cascade relay host %q", rawHost)
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum < 1 || portNum > 65535 {
		return fmt.Errorf("invalid cascade relay port %q", portStr)
	}

	cfg.RelayHost = host
	cfg.RelayPort = uint16(portNum)
	return nil
}

func formatPort(v any) (string, error) {
	switch p := v.(type) {
	case json.Number:
		n, err := p.Int64()
		if err != nil || n < 1 || n > 65535 {
			return "", fmt.Errorf("invalid port %s", p.String())
		}
		return strconv.FormatInt(n, 10), nil
	case float64:
		if p != float64(int(p)) || p < 1 || p > 65535 {
			return "", fmt.Errorf("invalid port %v", p)
		}
		return strconv.Itoa(int(p)), nil
	case string:
		p = strings.TrimSpace(p)
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", fmt.Errorf("invalid port %q", p)
		}
		return strconv.Itoa(n), nil
	default:
		return "", fmt.Errorf("unsupported port type %T", v)
	}
}

func applyJSONMTU(cfg *TransportConfig, raw any) {
	switch m := raw.(type) {
	case json.Number:
		if v, err := m.Int64(); err == nil {
			cfg.MTU = int(v)
		}
	case string:
		if v, err := strconv.Atoi(strings.TrimSpace(m)); err == nil {
			cfg.MTU = v
		}
	case float64:
		cfg.MTU = int(m)
	}
}
