// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
)

const (
	// MinSubnetPrefixBits prevents accidentally hijacking massive address ranges (e.g. /0 or /4).
	MinSubnetPrefixBits = 8
	// MaxSubnetCommentLen caps human labels stored alongside site-to-site subnet routes.
	MaxSubnetCommentLen = 64
)

// SubnetRoute routes an explicit IPv4 CIDR (typically remote RFC1918 site-to-site subnet)
// through a VPN policy table before the global RFC1918 LAN bypass rules fire.
// AllowInbound defaults to true when nil so explicitly configured S2S subnets work
// bidirectionally (LAN <-> VPN); set AllowInbound to false for outbound-only S2S.
// AllowRouterInput is opt-in (default false) and permits inbound INPUT traffic from
// this S2S subnet directly to the router itself (WebUI/SSH/DNS).
type SubnetRoute struct {
	CIDR             string `json:"cidr"`
	RouteID          uint32 `json:"route_id"`
	Comment          string `json:"comment,omitempty"`
	AllowInbound     *bool  `json:"allow_inbound,omitempty"`
	AllowRouterInput bool   `json:"allow_router_input,omitempty"`
}

// IsInboundAllowed reports whether inbound NEW traffic from this S2S subnet to the LAN bridge is permitted.
func (r SubnetRoute) IsInboundAllowed() bool {
	return r.AllowInbound == nil || *r.AllowInbound
}

var reservedBlockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

// NormalizeSubnetRoute validates and canonicalizes a single SubnetRoute.
func NormalizeSubnetRoute(r SubnetRoute) (SubnetRoute, error) {
	raw := strings.TrimSpace(r.CIDR)
	if raw == "" {
		return SubnetRoute{}, errors.New("subnet: cidr cannot be empty")
	}
	p, err := netip.ParsePrefix(raw)
	if err != nil {
		return SubnetRoute{}, fmt.Errorf("subnet: invalid CIDR %q: %w", raw, err)
	}
	if !p.Addr().Is4() {
		return SubnetRoute{}, fmt.Errorf("subnet: IPv6 CIDR %q is not supported (IPv4 only)", raw)
	}
	if p.Bits() < MinSubnetPrefixBits || p.Bits() > 32 {
		return SubnetRoute{}, fmt.Errorf("subnet: prefix length /%d out of allowed range /%d../32", p.Bits(), MinSubnetPrefixBits)
	}
	p = p.Masked()
	for _, blocked := range reservedBlockedPrefixes {
		if p.Overlaps(blocked) {
			return SubnetRoute{}, fmt.Errorf("subnet: %s overlaps reserved range %s", p, blocked)
		}
	}

	routeID := r.RouteID
	if routeID == 0 {
		routeID = 1
	}
	if routeID > MaxRouteID {
		return SubnetRoute{}, fmt.Errorf("subnet: route_id %d exceeds maximum %d", routeID, MaxRouteID)
	}

	comment := strings.TrimSpace(r.Comment)
	if len(comment) > MaxSubnetCommentLen {
		return SubnetRoute{}, fmt.Errorf("subnet: comment exceeds %d characters", MaxSubnetCommentLen)
	}
	if strings.ContainsAny(comment, "\r\n") {
		return SubnetRoute{}, errors.New("subnet: comment must not contain newlines")
	}

	var allowInbound *bool
	if r.AllowInbound != nil {
		allowInbound = new(*r.AllowInbound)
	}

	return SubnetRoute{
		CIDR:             p.String(),
		RouteID:          routeID,
		Comment:          comment,
		AllowInbound:     allowInbound,
		AllowRouterInput: r.AllowRouterInput,
	}, nil
}

// ValidateSubnetRoutes validates a slice of SubnetRoute entries and rejects duplicate CIDRs.
func ValidateSubnetRoutes(routes []SubnetRoute) error {
	seen := make(map[string]struct{}, len(routes))
	for i, r := range routes {
		norm, err := NormalizeSubnetRoute(r)
		if err != nil {
			return fmt.Errorf("config: site_to_site_subnets[%d]: %w", i, err)
		}
		if _, dup := seen[norm.CIDR]; dup {
			return fmt.Errorf("config: duplicate site-to-site subnet %q", norm.CIDR)
		}
		seen[norm.CIDR] = struct{}{}
	}
	return nil
}

// CheckSubnetLockout ensures cidr does not overlap any local LAN subnet on the router.
func CheckSubnetLockout(cidr string, localPrefixes []netip.Prefix) error {
	p, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	if err != nil {
		return fmt.Errorf("subnet: invalid CIDR %q: %w", cidr, err)
	}
	p = p.Masked()
	for _, local := range localPrefixes {
		if !local.IsValid() || !local.Addr().Is4() {
			continue
		}
		localMasked := local.Masked()
		if p.Overlaps(localMasked) {
			return fmt.Errorf("subnet: %s overlaps local LAN subnet %s (self-lockout prevented)", p, localMasked)
		}
	}
	return nil
}

// FilterSafeSubnetRoutes partitions routes into safe-to-apply entries and entries skipped due to LAN overlap.
func FilterSafeSubnetRoutes(routes []SubnetRoute, localPrefixes []netip.Prefix) (safe, skipped []SubnetRoute) {
	safe = make([]SubnetRoute, 0, len(routes))
	for _, r := range routes {
		norm, err := NormalizeSubnetRoute(r)
		if err != nil {
			skipped = append(skipped, r)
			continue
		}
		if err := CheckSubnetLockout(norm.CIDR, localPrefixes); err != nil {
			skipped = append(skipped, norm)
			continue
		}
		safe = append(safe, norm)
	}
	return safe, skipped
}

// LocalInterfacePrefixes discovers masked IPv4 prefixes assigned to ifaceName.
// Returns nil if the interface does not exist or has no IPv4 addresses.
func LocalInterfacePrefixes(ifaceName string) []netip.Prefix {
	name := strings.TrimSpace(ifaceName)
	if name == "" {
		return nil
	}
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return nil
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return nil
	}
	out := make([]netip.Prefix, 0, len(addrs))
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 == nil {
			continue
		}
		ones, bits := ipNet.Mask.Size()
		if bits != 32 || ones <= 0 || ones > 32 {
			continue
		}
		addr, ok := netip.AddrFromSlice(ip4)
		if !ok {
			continue
		}
		out = append(out, netip.PrefixFrom(addr, ones).Masked())
	}
	return out
}
