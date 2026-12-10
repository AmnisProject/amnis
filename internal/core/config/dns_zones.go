// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// SplitDNSZone forwards DNS queries for Domain (and all subdomains) to a dedicated
// internal/private DNS resolver instead of public DoH or default upstreams.
type SplitDNSZone struct {
	Domain   string `json:"domain"`
	Upstream string `json:"upstream"`
}

// NormalizeSplitDNSZone validates and canonicalizes a SplitDNSZone entry.
func NormalizeSplitDNSZone(z SplitDNSZone) (SplitDNSZone, error) {
	domain := strings.ToLower(strings.TrimSpace(z.Domain))
	domain = strings.Trim(domain, ".")
	if domain == "" {
		return SplitDNSZone{}, errors.New("split_dns: domain cannot be empty")
	}
	if len(domain) > 253 {
		return SplitDNSZone{}, fmt.Errorf("split_dns: domain %q exceeds 253 characters", domain)
	}
	if strings.ContainsAny(domain, " \t\r\n/:") || strings.Contains(domain, "..") {
		return SplitDNSZone{}, fmt.Errorf("split_dns: invalid domain %q", z.Domain)
	}
	for _, lbl := range strings.Split(domain, ".") {
		if lbl == "" || len(lbl) > 63 {
			return SplitDNSZone{}, fmt.Errorf("split_dns: invalid label in domain %q", z.Domain)
		}
		for i := 0; i < len(lbl); i++ {
			ch := lbl[i]
			valid := (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_'
			if !valid {
				return SplitDNSZone{}, fmt.Errorf("split_dns: invalid character %q in domain %q", ch, z.Domain)
			}
		}
	}

	upstream, err := normalizeZoneUpstream(z.Upstream)
	if err != nil {
		return SplitDNSZone{}, err
	}
	return SplitDNSZone{Domain: domain, Upstream: upstream}, nil
}

func normalizeZoneUpstream(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("split_dns: upstream cannot be empty")
	}
	if ip, err := netip.ParseAddr(s); err == nil {
		return net.JoinHostPort(ip.String(), "53"), nil
	}
	host, portStr, err := net.SplitHostPort(s)
	if err != nil {
		return "", fmt.Errorf("split_dns: invalid upstream %q (expected IP or IP:port)", raw)
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return "", fmt.Errorf("split_dns: upstream host %q must be an IP address", host)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("split_dns: invalid upstream port %q", portStr)
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(port)), nil
}

// ValidateSplitDNSZones validates all zones and rejects duplicate canonical domains.
func ValidateSplitDNSZones(zones []SplitDNSZone) error {
	seen := make(map[string]struct{}, len(zones))
	for i, z := range zones {
		norm, err := NormalizeSplitDNSZone(z)
		if err != nil {
			return fmt.Errorf("config: dns.split_zones[%d]: %w", i, err)
		}
		if _, dup := seen[norm.Domain]; dup {
			return fmt.Errorf("config: duplicate split_dns zone %q", norm.Domain)
		}
		seen[norm.Domain] = struct{}{}
	}
	return nil
}
