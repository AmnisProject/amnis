// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"context"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
)

// Coordinator orchestrates domain and L3 CIDR unlock lists with atomic engine swaps
// and optional IPSet synchronization for CIDR ranges.
type Coordinator struct {
	activeEngine atomic.Pointer[Engine]
	l3           EngineL3
	fetcher      SourceFetcher
	normalizer   Normalizer
	cache        *CacheManager
	logger       *slog.Logger

	refreshMu sync.Mutex
	mu        sync.RWMutex
	providers map[string]*Provider
	ipset     IPSetBatchAdder
	ipsetName string
}

// NewCoordinator initializes the ULM orchestration hub.
func NewCoordinator(
	initial Engine,
	l3 EngineL3,
	fetcher SourceFetcher,
	norm Normalizer,
	cache *CacheManager,
	logger *slog.Logger,
) *Coordinator {
	if logger == nil {
		logger = slog.Default()
	}
	c := &Coordinator{
		l3:         l3,
		fetcher:    fetcher,
		normalizer: norm,
		cache:      cache,
		logger:     logger.With(slog.String("component", "ulm-coordinator")),
		providers:  make(map[string]*Provider),
	}
	c.activeEngine.Store(&initial)
	return c
}

// SetIPSetSink attaches a kernel IPSet target so L3 CIDR entries are injected on Boot and RefreshAll.
func (c *Coordinator) SetIPSetSink(ipset IPSetBatchAdder, setName string) {
	c.mu.Lock()
	c.ipset = ipset
	c.ipsetName = setName
	c.mu.Unlock()
}

// ReplaceProviders atomically replaces the registered ULM provider set for hot-reload.
func (c *Coordinator) ReplaceProviders(list []*Provider) {
	c.mu.Lock()
	next := make(map[string]*Provider, len(list))
	for _, p := range list {
		if p != nil && p.ID != "" {
			next[p.ID] = p
		}
	}
	c.providers = next
	c.mu.Unlock()
}

// GetActiveEngine returns the current operational domain matching engine.
func (c *Coordinator) GetActiveEngine() Engine {
	return *c.activeEngine.Load()
}

// CIDRs returns all active VPN-routed L3 CIDR prefixes loaded into the coordinator.
func (c *Coordinator) CIDRs() []string {
	if c.l3 == nil {
		return nil
	}
	return c.l3.CIDRs()
}

// CIDRsByRoute groups active VPN-routed L3 CIDR prefixes by their logical RouteID.
func (c *Coordinator) CIDRsByRoute() map[RouteID][]string {
	if c.l3 == nil {
		return nil
	}
	res := make(map[RouteID][]string)
	if provider, ok := c.l3.(interface{ Entries() []IPEntry }); ok {
		for _, entry := range provider.Entries() {
			if entry.RouteID == RouteBypass {
				continue
			}
			rid := entry.RouteID
			if rid < RouteDefault {
				rid = RouteDefault
			}
			res[rid] = append(res[rid], entry.Net.String())
		}
		return res
	}
	if cidrs := c.l3.CIDRs(); len(cidrs) > 0 {
		res[RouteDefault] = cidrs
	}
	return res
}

// RegisterProvider adds a source to the coordinator.
func (c *Coordinator) RegisterProvider(p *Provider) {
	c.mu.Lock()
	c.providers[p.ID] = p
	c.mu.Unlock()
	c.logger.Debug("provider registered", slog.String("provider", p.ID), slog.String("name", p.Name))
}

// Boot performs cold start by loading all providers from local shadow cache and syncing L3 CIDRs.
func (c *Coordinator) Boot(ctx context.Context, factory func() Engine) error {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	c.logger.Info("performing cold boot from shadow cache")

	newEngine := factory()
	if c.l3 != nil {
		c.l3.Clear()
	}

	providers := c.snapshotProviders()
	for _, p := range providers {
		if err := c.loadFromCacheToEngine(ctx, p, newEngine, c.l3); err != nil {
			c.logger.Debug("cache miss during boot", slog.String("provider", p.ID))
		}
	}

	c.activeEngine.Store(&newEngine)
	c.syncL3CIDRs(ctx)
	c.logger.Info("cold boot complete", slog.Int("count", len(providers)))
	return nil
}

// RefreshAll updates all registered providers, falling back to cache per failed provider
// and preserving the previous active engine if all providers fail completely.
func (c *Coordinator) RefreshAll(ctx context.Context, factory func() Engine) error {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	c.logger.Info("initiating full providers refresh")

	providers := c.snapshotProviders()
	if len(providers) == 0 {
		return nil
	}

	newEngine := factory()
	stagedL3 := NewL3Engine()
	loadedAny := false

	for _, p := range providers {
		if err := c.refreshProvider(ctx, p, newEngine, stagedL3); err != nil {
			c.logger.Error("failed to refresh provider, falling back to cache",
				slog.String("provider", p.ID),
				slog.Any("error", err))
			if cacheErr := c.loadFromCacheToEngine(ctx, p, newEngine, stagedL3); cacheErr == nil {
				loadedAny = true
			}
			continue
		}
		loadedAny = true
	}

	if !loadedAny {
		c.logger.Warn("all ULM providers failed during refresh; keeping previous active index")
		return nil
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

	c.mu.RLock()
	var totalEntries uint64
	for _, p := range providers {
		totalEntries += p.Entries
	}
	c.mu.RUnlock()

	c.activeEngine.Store(&newEngine)
	c.syncL3CIDRs(ctx)
	c.logger.Info("full refresh complete, engine swapped",
		slog.Uint64("entries", totalEntries),
		slog.Int("count", stagedL3.Count()))
	return nil
}

func (c *Coordinator) snapshotProviders() []*Provider {
	c.mu.RLock()
	providers := make([]*Provider, 0, len(c.providers))
	for _, p := range c.providers {
		providers = append(providers, p)
	}
	c.mu.RUnlock()
	sort.Slice(providers, func(i, j int) bool {
		return providers[i].ID < providers[j].ID
	})
	return providers
}

// ProviderEntries returns a snapshot of loaded entry counts keyed by provider ID.
func (c *Coordinator) ProviderEntries() map[string]uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]uint64, len(c.providers))
	for id, p := range c.providers {
		out[id] = p.Entries
	}
	return out
}

// MatchDomainSource matches domain against the active Radix engine and returns the originating list name.
func (c *Coordinator) MatchDomainSource(domain string) (RouteID, string, bool) {
	eng := c.GetActiveEngine()
	if eng == nil {
		return RouteBypass, "", false
	}
	if sm, ok := eng.(interface {
		MatchWithSource(string) (RouteID, string, bool)
	}); ok {
		return sm.MatchWithSource(domain)
	}
	id, matched := eng.Match(domain)
	return id, "", matched
}
