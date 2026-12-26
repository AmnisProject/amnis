// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"context"
	"net"
	"strings"
)

func isRemoteProviderURL(raw string) bool {
	u := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

func providerPriority(p *Provider) uint8 {
	if p != nil && (p.ID == "custom-local" || p.ID == "custom-bypass") {
		return PriorityCustom
	}
	return PriorityNormal
}

// ReloadLocal rebuilds the active Radix and L3 engines immediately by reading local
// providers from disk and remote providers from shadow-cache (fetching remote only on cache miss).
func (c *Coordinator) ReloadLocal(ctx context.Context, factory func() Engine) error {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	providers := c.snapshotProviders()
	if len(providers) == 0 {
		newEngine := factory()
		if c.l3 != nil {
			c.l3.Clear()
		}
		c.activeEngine.Store(&newEngine)
		return nil
	}

	newEngine := factory()
	stagedL3 := NewL3Engine()
	for _, p := range providers {
		if isRemoteProviderURL(p.URL) {
			if cacheErr := c.loadFromCacheToEngine(ctx, p, newEngine, stagedL3); cacheErr != nil {
				_ = c.refreshProvider(ctx, p, newEngine, stagedL3)
			}
			continue
		}
		if err := c.refreshProvider(ctx, p, newEngine, stagedL3); err != nil {
			_ = c.loadFromCacheToEngine(ctx, p, newEngine, stagedL3)
		}
	}

	if c.l3 != nil {
		c.l3.Clear()
		for _, entry := range stagedL3.Entries() {
			if sa, ok := c.l3.(sourceAwareL3Engine); ok {
				_ = sa.AddWithSource(entry.Net.String(), entry.RouteID, entry.Source)
			} else {
				_ = c.l3.Add(entry.Net.String(), entry.RouteID)
			}
		}
	}

	c.activeEngine.Store(&newEngine)
	c.syncL3CIDRs(ctx)
	return nil
}

// MatchIP checks whether ip matches an active L3 CIDR rule (including RouteBypass).
func (c *Coordinator) MatchIP(ip net.IP) (RouteID, string, bool) {
	if c.l3 == nil {
		return RouteBypass, "", false
	}
	if matcher, ok := c.l3.(interface {
		MatchIP(net.IP) (RouteID, string, bool)
	}); ok {
		return matcher.MatchIP(ip)
	}
	return RouteBypass, "", false
}

// RemoveProviderCache deletes the shadow-cache file for a removed provider ID.
func (c *Coordinator) RemoveProviderCache(id string) {
	if c.cache != nil && id != "" {
		_ = c.cache.RemoveCache(&Provider{ID: id})
	}
}
