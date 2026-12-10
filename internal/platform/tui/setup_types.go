// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
)

// SetupContext aggregates operator selections across all interactive setup stages.
type SetupContext struct {
	AuditReport      *keenetic.AuditReport
	SelectedProfile  *vpn.ProfileMeta
	Relay            *config.RelayConfig
	SelectedULMs     map[string]bool
	DisableIPv6      bool
	ForceDoH         bool
	LocalDNSUpstream string
}

// ULMTemplate describes a curated built-in, community, or local unlock/bypass list.
type ULMTemplate struct {
	ID       string
	Name     string
	Category string
	URL      string
	Desc     string
	RouteID  uint32
	BuiltIn  bool
}

// DefaultRecommendedULMs returns the default enabled ULM provider IDs for new setups
// directly from the unified lists/catalog.yaml manifest.
func DefaultRecommendedULMs() map[string]bool {
	return catalog.MustLoad().DefaultEnabledIDs()
}

// ULMMarketplace returns the ordered list of unlock and bypass providers from lists/catalog.yaml.
func ULMMarketplace() []ULMTemplate {
	entries := catalog.MustLoad().All()
	out := make([]ULMTemplate, 0, len(entries))
	for i := range entries {
		e := &entries[i]
		out = append(out, ULMTemplate{
			ID:       e.ID,
			Name:     e.Name,
			Category: e.Category,
			URL:      e.EffectiveSource(),
			Desc:     e.Description,
			RouteID:  e.RouteID,
			BuiltIn:  e.Kind == catalog.KindBuiltin,
		})
	}
	return out
}
