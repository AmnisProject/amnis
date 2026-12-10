// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"context"
	"strings"
	"sync"

	"github.com/AmnisProject/amnis/internal/core/config"
)

// SplitZoneRouter matches DNS query domains against private Split-DNS zones
// using longest-suffix precedence so internal domains never leak to public DoH.
type SplitZoneRouter struct {
	mu    sync.RWMutex
	zones map[string]string // canonical lowercase zone domain -> ip:port
}

// NewSplitZoneRouter initializes an empty thread-safe SplitZoneRouter.
func NewSplitZoneRouter() *SplitZoneRouter {
	return &SplitZoneRouter{}
}

// Set replaces all configured split-DNS zones atomically.
func (r *SplitZoneRouter) Set(zones []config.SplitDNSZone) {
	next := make(map[string]string, len(zones))
	for _, z := range zones {
		norm, err := config.NormalizeSplitDNSZone(z)
		if err != nil {
			continue
		}
		next[norm.Domain] = norm.Upstream
	}
	r.mu.Lock()
	r.zones = next
	r.mu.Unlock()
}

// Resolve finds the most specific configured zone matching domain (exact or subdomain).
func (r *SplitZoneRouter) Resolve(domain string) (zoneDomain, upstream string, ok bool) {
	if r == nil {
		return "", "", false
	}
	r.mu.RLock()
	zones := r.zones
	r.mu.RUnlock()
	if len(zones) == 0 {
		return "", "", false
	}

	cur := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	for cur != "" {
		if up, found := zones[cur]; found {
			return cur, up, true
		}
		dot := strings.IndexByte(cur, '.')
		if dot < 0 || dot+1 >= len(cur) {
			break
		}
		cur = cur[dot+1:]
	}
	return "", "", false
}

// SetSplitZones hot-updates private Split-DNS zones on the running DNS bridge.
func (b *AmnisDNSBridge) SetSplitZones(zones []config.SplitDNSZone) {
	b.mu.Lock()
	if b.splitZones == nil {
		b.splitZones = NewSplitZoneRouter()
	}
	router := b.splitZones
	b.mu.Unlock()
	router.Set(zones)
}

type dnsSettingsSnapshot struct {
	upstreamAddr  string
	listenPort    int
	disableIPv6   bool
	allowFallback bool
	builtInDoH    bool
	dohClient     *DoHClient
	splitZones    *SplitZoneRouter
	ctx           context.Context
}

func (b *AmnisDNSBridge) snapshotSettings() dnsSettingsSnapshot {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return dnsSettingsSnapshot{
		upstreamAddr:  b.upstreamAddr,
		listenPort:    b.listenPort,
		disableIPv6:   b.disableIPv6,
		allowFallback: b.allowPlaintextFallback,
		builtInDoH:    b.builtInDoH,
		dohClient:     b.dohClient,
		splitZones:    b.splitZones,
		ctx:           b.ctx,
	}
}
