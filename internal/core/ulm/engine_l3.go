// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"fmt"
	"net"
	"sync"
)

// IPEntry represents a single L3 CIDR routing entry.
type IPEntry struct {
	Net     net.IPNet
	RouteID RouteID
	Source  string
}

// L3Engine stores deduplicated IPv4 CIDR ranges for direct kernel IPSet injection.
type L3Engine struct {
	mu      sync.RWMutex
	subnets []IPEntry
	seen    map[string]int
}

// NewL3Engine initializes an empty deduplicating L3 CIDR store.
func NewL3Engine() *L3Engine {
	return &L3Engine{
		subnets: make([]IPEntry, 0),
		seen:    make(map[string]int),
	}
}

// Add parses, normalizes, and inserts an IPv4 CIDR range into the engine.
func (e *L3Engine) Add(cidr string, id RouteID) error {
	return e.AddWithSource(cidr, id, "")
}

// AddWithSource inserts a safe public IPv4 CIDR range tagged with its originating list name.
func (e *L3Engine) AddWithSource(cidr string, id RouteID, source string) error {
	ip, ipNet, err := net.ParseCIDR(cidr)
	if err != nil {
		return fmt.Errorf("ulm-l3: invalid cidr format '%s': %w", cidr, err)
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return fmt.Errorf("ulm-l3: IPv6 CIDR not supported on Kernel 4.9: %s", cidr)
	}
	ones, _ := ipNet.Mask.Size()
	if ones < 8 {
		return fmt.Errorf("ulm-l3: refusing overly broad CIDR (/%d < /8): %s", ones, cidr)
	}
	if isDisallowedL3IPv4(ipNet.IP.To4()) {
		return fmt.Errorf("ulm-l3: refusing private or reserved CIDR: %s", cidr)
	}

	canonical := ipNet.String()

	e.mu.Lock()
	defer e.mu.Unlock()

	if idx, dup := e.seen[canonical]; dup {
		// RouteBypass (0) deterministically overrides any unlock route on the exact same prefix.
		if id == RouteBypass && e.subnets[idx].RouteID != RouteBypass {
			e.subnets[idx].RouteID = RouteBypass
			e.subnets[idx].Source = source
		}
		return nil
	}
	e.seen[canonical] = len(e.subnets)
	e.subnets = append(e.subnets, IPEntry{
		Net:     *ipNet,
		RouteID: id,
		Source:  source,
	})
	return nil
}

func isDisallowedL3IPv4(ip4 net.IP) bool {
	if ip4 == nil {
		return true
	}
	if ip4.IsUnspecified() || ip4.IsLoopback() || ip4.IsPrivate() ||
		ip4.IsLinkLocalUnicast() || ip4.IsLinkLocalMulticast() || ip4.IsMulticast() {
		return true
	}
	// Reject RFC 6598 CGNAT (100.64.0.0/10) and reserved 240.0.0.0/4.
	return (ip4[0] == 100 && ip4[1]&0xc0 == 64) || ip4[0] >= 240
}

// MatchIP finds the most specific (longest-prefix) CIDR entry containing ip.
// On equal prefix lengths, RouteBypass (0) takes precedence.
func (e *L3Engine) MatchIP(ip net.IP) (RouteID, string, bool) {
	ip4 := ip.To4()
	if ip4 == nil {
		return RouteBypass, "", false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	bestOnes := -1
	var bestRoute RouteID
	var bestSource string
	matched := false
	for i := range e.subnets {
		if !e.subnets[i].Net.Contains(ip4) {
			continue
		}
		ones, _ := e.subnets[i].Net.Mask.Size()
		if !matched || ones > bestOnes || (ones == bestOnes && e.subnets[i].RouteID == RouteBypass) {
			matched = true
			bestOnes = ones
			bestRoute = e.subnets[i].RouteID
			bestSource = e.subnets[i].Source
		}
	}
	if !matched {
		return RouteBypass, "", false
	}
	return bestRoute, bestSource, true
}

// Entries returns a copy of all stored L3 entries.
func (e *L3Engine) Entries() []IPEntry {
	e.mu.RLock()
	defer e.mu.RUnlock()

	res := make([]IPEntry, len(e.subnets))
	copy(res, e.subnets)
	return res
}

// CIDRs returns canonical CIDR strings for all entries routed through VPN (RouteID != RouteBypass).
func (e *L3Engine) CIDRs() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()

	res := make([]string, 0, len(e.subnets))
	for i := range e.subnets {
		if e.subnets[i].RouteID == RouteBypass {
			continue
		}
		res = append(res, e.subnets[i].Net.String())
	}
	return res
}

// Clear removes all entries from the L3 engine.
func (e *L3Engine) Clear() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.subnets = make([]IPEntry, 0)
	e.seen = make(map[string]int)
}

// Count returns the number of stored unique CIDR ranges.
func (e *L3Engine) Count() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.subnets)
}
