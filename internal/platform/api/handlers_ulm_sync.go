// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/ulm"
)

func (s *Server) userListsDir() string {
	base := filepath.Dir(s.deps.CustomListPath)
	if base == "" || base == "." {
		base = platform.DefaultPaths().ConfigDir
	}
	return filepath.Join(base, "lists")
}

func isUserOrExternalProvider(id string) bool {
	return strings.HasPrefix(id, "user-") || strings.HasPrefix(id, "ext-")
}

func (s *Server) syncCustomIPSet(ctx context.Context, ips []string, isBypass bool, routeID uint32) {
	if s.deps.NetMgr == nil || len(ips) == 0 {
		return
	}
	valid := make([]string, 0, len(ips))
	for _, raw := range ips {
		ip := net.ParseIP(strings.TrimSpace(raw))
		if ip != nil && ip.To4() != nil && !ip.IsPrivate() && !ip.IsLoopback() {
			valid = append(valid, ip.To4().String())
		}
	}
	if len(valid) == 0 {
		return
	}
	if isBypass {
		var cfg *config.AmnisConfig
		if s.deps.ConfigMgr != nil {
			cfg = s.deps.ConfigMgr.Get()
		}
		for _, pol := range config.ActiveRoutePolicies(cfg) {
			for _, ip := range valid {
				_ = s.deps.NetMgr.IPSet().Delete(ctx, pol.IPSetName, ip)
			}
		}
		return
	}
	targetSet := config.ResolveRoutePolicy(routeID).IPSetName
	_ = s.deps.NetMgr.IPSet().AddBatch(ctx, targetSet, valid)
}

func (s *Server) syncCoordProviders() bool {
	if s.deps.ULMCoord == nil || s.deps.ConfigMgr == nil {
		return false
	}
	cfg := s.deps.ConfigMgr.Get()
	if cfg == nil {
		return false
	}
	provs := make([]*ulm.Provider, 0, len(cfg.ULM.Providers))
	for _, pc := range cfg.ULM.Providers {
		provs = append(provs, &ulm.Provider{ID: pc.ID, Name: pc.Name, URL: pc.URL, RouteID: ulm.RouteID(pc.RouteID), Tags: pc.Tags})
	}
	s.deps.ULMCoord.ReplaceProviders(provs)
	return true
}

func (s *Server) hotReloadULMLocal(parent context.Context) {
	if !s.syncCoordProviders() {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	_ = s.deps.ULMCoord.ReloadLocal(ctx, func() ulm.Engine { return ulm.NewRadixEngine(s.log.Logger) })
}

func (s *Server) hotReloadULM(parent context.Context) {
	if !s.syncCoordProviders() {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	_ = s.deps.ULMCoord.RefreshAll(ctx, func() ulm.Engine { return ulm.NewRadixEngine(s.log.Logger) })
}
