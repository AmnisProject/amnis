package config

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// RelayConfig defines an optional L4 UDP relay (Amnezia Cascade) endpoint
// applied on top of a stored VPN profile or system Wireguard* tunnel without losing the original endpoint.
type RelayConfig struct {
	Enabled      bool   `json:"enabled"`
	Host         string `json:"host"`
	Port         uint16 `json:"port"`
	OrigEndpoint string `json:"orig_endpoint,omitempty"`
}

// ParseRelayEndpoint parses a "host:port" string into an enabled RelayConfig.
func ParseRelayEndpoint(raw string) (*RelayConfig, error) {
	raw = strings.TrimSpace(raw)
	host, portStr, err := net.SplitHostPort(raw)
	if err != nil {
		return nil, fmt.Errorf("config: invalid relay endpoint %q (expected host:port): %w", raw, err)
	}
	portNum, err := strconv.Atoi(strings.TrimSpace(portStr))
	if err != nil || portNum < 1 || portNum > 65535 {
		return nil, fmt.Errorf("config: invalid relay port %q (expected 1..65535)", portStr)
	}
	relay := &RelayConfig{
		Enabled: true,
		Host:    strings.TrimSpace(host),
		Port:    uint16(portNum),
	}
	if err := relay.Validate(); err != nil {
		return nil, err
	}
	return relay, nil
}

// Endpoint returns the host:port address of the relay, or empty string if incomplete.
func (r *RelayConfig) Endpoint() string {
	if r == nil || strings.TrimSpace(r.Host) == "" || r.Port == 0 {
		return ""
	}
	return net.JoinHostPort(strings.TrimSpace(r.Host), strconv.Itoa(int(r.Port)))
}

// Validate checks that an enabled or configured relay has a valid host and UDP port.
func (r *RelayConfig) Validate() error {
	if r == nil {
		return nil
	}
	host := strings.TrimSpace(r.Host)
	if !r.Enabled && host == "" && r.Port == 0 {
		return nil
	}
	if host == "" {
		return errors.New("config: relay host cannot be empty")
	}
	if strings.ContainsAny(host, " \t\r\n/\\") {
		return fmt.Errorf("config: invalid relay host %q", host)
	}
	if r.Port == 0 {
		return errors.New("config: relay port must be in range 1..65535")
	}
	return nil
}
