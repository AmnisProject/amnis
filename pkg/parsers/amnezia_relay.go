package parsers

import (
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
