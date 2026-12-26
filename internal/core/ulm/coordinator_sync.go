// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

func (c *Coordinator) syncL3CIDRs(ctx context.Context) {
	c.mu.RLock()
	sink, setName := c.ipset, c.ipsetName
	c.mu.RUnlock()

	if sink == nil || setName == "" || c.l3 == nil {
		return
	}
	byRoute := c.CIDRsByRoute()
	for routeID, cidrs := range byRoute {
		if routeID == RouteBypass || len(cidrs) == 0 {
			continue
		}
		targetSet := setName
		if routeID > RouteDefault {
			targetSet = fmt.Sprintf("%s_%d", setName, routeID)
		}
		if err := sink.AddBatch(ctx, targetSet, cidrs); err != nil {
			c.logger.Warn("failed to inject ULM L3 CIDRs into ipset",
				slog.String("ipset", targetSet),
				slog.Int("count", len(cidrs)),
				slog.Any("error", err))
			continue
		}
		c.logger.Info("injected ULM L3 CIDRs into ipset",
			slog.String("ipset", targetSet),
			slog.Int("count", len(cidrs)))
	}
}

func (c *Coordinator) refreshProvider(ctx context.Context, p *Provider, engine Engine, l3 EngineL3) error {
	c.mu.Lock()
	p.Status = StatusFetching
	p.LastAttempt = time.Now().Unix()
	prevEntries, routeID := p.Entries, p.RouteID
	c.mu.Unlock()

	r, err := c.fetcher.Fetch(ctx, p)
	if err != nil {
		c.setProviderStatus(p, StatusError)
		return err
	}

	tr, commit := c.cache.SaveWithTee(ctx, p, r)
	srcLabel := providerSourceLabel(p)
	type stagedItem struct {
		content string
		ctype   ContentType
	}
	staged := make([]stagedItem, 0, 256)
	err = c.normalizer.Normalize(ctx, tr, func(content string, ctype ContentType) {
		staged = append(staged, stagedItem{content: content, ctype: ctype})
	})
	_ = tr.Close()

	if err != nil {
		if d, ok := tr.(interface{ Discard() }); ok {
			d.Discard()
		}
		c.setProviderStatus(p, StatusError)
		return err
	}

	count := uint64(len(staged))
	if isRemoteProviderURL(p.URL) && prevEntries > 0 && count < prevEntries/2 && count < 10 {
		if d, ok := tr.(interface{ Discard() }); ok {
			d.Discard()
		}
		c.setProviderStatus(p, StatusSuspicious)
		c.logger.Warn("sanity check failed: provider list significantly shrunken; discarding update",
			slog.String("provider", p.ID), slog.Uint64("entries", count))
		return fmt.Errorf("ulm: sanity check failed for %s (%d entries vs previous %d)", p.ID, count, prevEntries)
	}

	if err := commit(); err != nil {
		c.setProviderStatus(p, StatusError)
		return err
	}

	prio := providerPriority(p)
	for _, item := range staged {
		addNormalizedEntry(engine, l3, item.content, item.ctype, routeID, srcLabel, prio)
	}

	c.mu.Lock()
	p.Entries = count
	p.Status = StatusSuccess
	p.LastSuccess = time.Now().Unix()
	c.mu.Unlock()
	return nil
}

func (c *Coordinator) setProviderStatus(p *Provider, st ProviderStatus) {
	c.mu.Lock()
	p.Status = st
	c.mu.Unlock()
}

func (c *Coordinator) loadFromCacheToEngine(ctx context.Context, p *Provider, engine Engine, l3 EngineL3) error {
	r, err := c.cache.OpenCache(p)
	if err != nil {
		return fmt.Errorf("cache open: %w", err)
	}
	defer func() { _ = r.Close() }()

	c.mu.RLock()
	routeID := p.RouteID
	c.mu.RUnlock()

	srcLabel := providerSourceLabel(p)
	prio := providerPriority(p)
	var count uint64
	err = c.normalizer.Normalize(ctx, r, func(content string, ctype ContentType) {
		addNormalizedEntry(engine, l3, content, ctype, routeID, srcLabel, prio)
		count++
	})
	if err != nil {
		return err
	}

	c.mu.Lock()
	p.Entries = count
	p.Status = StatusSuccess
	p.LastSuccess = time.Now().Unix()
	c.mu.Unlock()
	return nil
}

type priorityAwareEngine interface {
	AddWithPriority(domain string, id RouteID, source string, prio uint8)
}

type sourceAwareEngine interface {
	AddWithSource(domain string, id RouteID, source string)
}

type sourceAwareL3Engine interface {
	AddWithSource(cidr string, id RouteID, source string) error
}

func providerSourceLabel(p *Provider) string {
	if p == nil {
		return ""
	}
	if p.Name != "" {
		return p.Name
	}
	return p.ID
}

func addNormalizedEntry(engine Engine, l3 EngineL3, content string, ctype ContentType, routeID RouteID, source string, prio uint8) {
	if ctype == TypeCIDR {
		if l3 != nil {
			if sa, ok := l3.(sourceAwareL3Engine); ok {
				_ = sa.AddWithSource(content, routeID, source)
			} else {
				_ = l3.Add(content, routeID)
			}
		}
		return
	}
	if pa, ok := engine.(priorityAwareEngine); ok {
		pa.AddWithPriority(content, routeID, source, prio)
		return
	}
	if sa, ok := engine.(sourceAwareEngine); ok {
		sa.AddWithSource(content, routeID, source)
		return
	}
	engine.Add(content, routeID)
}
