// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package parsers

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// validateAWGConfig strictly enforces AmneziaWG 3.1+ Mode A parameters and rejects legacy/malformed configs.
func validateAWGConfig(cfg *TransportConfig) error {
	if cfg == nil {
		return errors.New("invalid AWG config: nil")
	}

	// Enforce AWG 3.1+ Mode A first so legacy configs always receive ErrLegacyAWGVersion.
	hpk, _ := cfg.Obfs["HeaderProtectionKey"].(string)
	hpk = strings.TrimSpace(hpk)
	if hpk == "" {
		return ErrLegacyAWGVersion
	}
	if err := validateHeaderProtectionKey(hpk); err != nil {
		return err
	}

	if err := validateWGKey("PrivateKey", cfg.Auth["PrivateKey"], true); err != nil {
		return err
	}
	if err := validateWGKey("PublicKey", cfg.Auth["PublicKey"], true); err != nil {
		return err
	}
	if err := validateWGKey("PresharedKey", cfg.Auth["PresharedKey"], false); err != nil {
		return err
	}
	if err := validateEndpoint(cfg.Endpoint); err != nil {
		return err
	}
	if err := validateNetworkFields(cfg); err != nil {
		return err
	}
	return validateObfsFields(cfg.Obfs)
}

func validateWGKey(name, val string, required bool) error {
	val = strings.TrimSpace(val)
	if val == "" {
		if required {
			return fmt.Errorf("invalid AWG config: missing %s", name)
		}
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(val)
	if err != nil || len(raw) != 32 {
		return fmt.Errorf("invalid AWG config: %s must be a 32-byte base64 key", name)
	}
	return nil
}

func validateHeaderProtectionKey(val string) error {
	if raw, err := base64.StdEncoding.DecodeString(val); err == nil && len(raw) == 32 {
		return nil
	}
	if raw, err := hex.DecodeString(val); err == nil && len(raw) == 32 {
		return nil
	}
	return errors.New("invalid AWG config: HeaderProtectionKey must be 32-byte base64 or 64-char hex")
}

func validateEndpoint(ep string) error {
	ep = strings.TrimSpace(ep)
	if ep == "" {
		return errors.New("invalid AWG config: missing Endpoint in [Peer]")
	}
	host, portStr, err := net.SplitHostPort(ep)
	if err != nil || strings.TrimSpace(host) == "" {
		return fmt.Errorf("invalid AWG config: malformed Endpoint %q", ep)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid AWG config: invalid Endpoint port %q", portStr)
	}
	return nil
}

func validateNetworkFields(cfg *TransportConfig) error {
	if cfg.MTU != 0 && (cfg.MTU < 576 || cfg.MTU > 65535) {
		return fmt.Errorf("invalid AWG config: MTU %d out of range [576..65535]", cfg.MTU)
	}
	for _, a := range cfg.Address {
		if _, err := netip.ParsePrefix(a); err != nil {
			if _, ipErr := netip.ParseAddr(a); ipErr != nil {
				return fmt.Errorf("invalid AWG config: invalid Address %q", a)
			}
		}
	}
	for _, a := range cfg.AllowedIPs {
		if _, err := netip.ParsePrefix(a); err != nil {
			return fmt.Errorf("invalid AWG config: invalid AllowedIPs entry %q", a)
		}
	}
	for _, d := range cfg.DNS {
		if _, err := netip.ParseAddr(d); err != nil {
			return fmt.Errorf("invalid AWG config: invalid DNS IP %q", d)
		}
	}
	return nil
}
