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
	seen    map[string]struct{}
}

// NewL3Engine initializes an empty deduplicating L3 CIDR store.
func NewL3Engine() *L3Engine {
	return &L3Engine{
		subnets: make([]IPEntry, 0),
		seen:    make(map[string]struct{}),
	}
}

// Add parses, normalizes, and inserts an IPv4 CIDR range into the engine.
func (e *L3Engine) Add(cidr string, id RouteID) error {
	return e.AddWithSource(cidr, id, "")
}

// AddWithSource inserts an IPv4 CIDR range tagged with its originating list name.
func (e *L3Engine) AddWithSource(cidr string, id RouteID, source string) error {
	ip, ipNet, err := net.ParseCIDR(cidr)
	if err != nil {
		return fmt.Errorf("ulm-l3: invalid cidr format '%s': %w", cidr, err)
	}
	if ip.To4() == nil {
		return fmt.Errorf("ulm-l3: IPv6 CIDR not supported on Kernel 4.9: %s", cidr)
	}
	ones, _ := ipNet.Mask.Size()
	if ones == 0 {
		return fmt.Errorf("ulm-l3: refusing /0 CIDR: %s", cidr)
	}

	canonical := ipNet.String()

	e.mu.Lock()
	defer e.mu.Unlock()

	if _, dup := e.seen[canonical]; dup {
		return nil
	}
	e.seen[canonical] = struct{}{}
	e.subnets = append(e.subnets, IPEntry{
		Net:     *ipNet,
		RouteID: id,
		Source:  source,
	})
	return nil
}

// MatchIP finds the first CIDR entry containing ip and returns its RouteID and source label.
func (e *L3Engine) MatchIP(ip net.IP) (RouteID, string, bool) {
	ip4 := ip.To4()
	if ip4 == nil {
		return RouteBypass, "", false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	for i := range e.subnets {
		if e.subnets[i].Net.Contains(ip4) {
			return e.subnets[i].RouteID, e.subnets[i].Source, true
		}
	}
	return RouteBypass, "", false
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
	e.seen = make(map[string]struct{})
}

// Count returns the number of stored unique CIDR ranges.
func (e *L3Engine) Count() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.subnets)
}
