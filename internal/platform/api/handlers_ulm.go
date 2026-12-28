// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func (s *Server) handleULMCatalog(w http.ResponseWriter, _ *http.Request) {
	cat := catalog.MustLoad()
	var active []config.ProviderConfig
	userLists := make([]config.ProviderConfig, 0)
	if s.deps.ConfigMgr != nil {
		if cfg := s.deps.ConfigMgr.Get(); cfg != nil {
			active = cfg.ULM.Providers
			for _, p := range active {
				if isUserOrExternalProvider(p.ID) {
					userLists = append(userLists, p)
				}
			}
		}
	}
	var entryCounts map[string]uint64
	if s.deps.ULMCoord != nil {
		entryCounts = s.deps.ULMCoord.ProviderEntries()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"catalog":          cat.All(),
		"active":           active,
		"user_lists":       userLists,
		"provider_entries": entryCounts,
		"custom_unlock":    readCustomLines(s.deps.CustomListPath),
		"custom_bypass":    readCustomLines(s.deps.CustomBypassPath),
		"default_ids":      cat.DefaultEnabledIDs(),
		"max_route_id":     config.MaxRouteID,
	})
}

func (s *Server) handleULMProvidersPut(w http.ResponseWriter, r *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	var req struct {
		Providers []config.ProviderConfig `json:"providers"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cat := catalog.MustLoad()
	var finalProviders []config.ProviderConfig
	if err := s.deps.ConfigMgr.Update(func(c *config.AmnisConfig) error {
		existingMap := make(map[string]config.ProviderConfig, len(c.ULM.Providers))
		for _, ex := range c.ULM.Providers {
			existingMap[ex.ID] = ex
		}

		resolved := make([]config.ProviderConfig, 0, len(req.Providers))
		seen := make(map[string]bool, len(req.Providers))
		for _, p := range req.Providers {
			id := strings.TrimSpace(p.ID)
			if id == "" || seen[id] {
				continue
			}
			if p.RouteID > config.MaxRouteID {
				return fmt.Errorf("invalid route_id %d for provider %s", p.RouteID, id)
			}
			if entry, ok := cat.ByID(id); ok {
				name := strings.TrimSpace(p.Name)
				if name == "" {
					name = entry.Name
				}
				resolved = append(resolved, config.ProviderConfig{
					ID:      entry.ID,
					Name:    name,
					URL:     entry.EffectiveSource(),
					RouteID: p.RouteID,
					Tags:    p.Tags,
				})
				seen[id] = true
				continue
			}
			if id == "custom-local" || id == "custom-bypass" || isUserOrExternalProvider(id) {
				ex, ok := existingMap[id]
				if !ok {
					return fmt.Errorf("unknown provider %q: create custom lists via /api/v1/ulm/lists", id)
				}
				// Preserve trusted server-managed URL/Name/Tags; only allow updating RouteID.
				ex.RouteID = p.RouteID
				resolved = append(resolved, ex)
				seen[id] = true
				continue
			}
			return fmt.Errorf("unknown catalog provider %q", id)
		}

		for _, existing := range c.ULM.Providers {
			if (existing.ID == "custom-local" || existing.ID == "custom-bypass" || isUserOrExternalProvider(existing.ID)) && !seen[existing.ID] {
				resolved = append(resolved, existing)
			}
		}
		c.ULM.Providers = resolved
		finalProviders = resolved
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	cat.SyncConfigured(r.Context(), finalProviders, s.log)
	s.hotReloadULMLocal(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{jsonKeyStatus: jsonStatusOK, "count": len(finalProviders)})
}

func (s *Server) handleULMCustomAdd(w http.ResponseWriter, r *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	var req struct {
		Entry   string   `json:"entry"`
		Action  string   `json:"action"` // "unlock" | "bypass"
		RouteID uint32   `json:"route_id"`
		IPs     []string `json:"ips,omitempty"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	entry, ok := normalizeCustomEntry(req.Entry)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid domain or IPv4 CIDR")
		return
	}

	isBypass := strings.EqualFold(strings.TrimSpace(req.Action), "bypass")
	targetPath, oppositePath := s.deps.CustomListPath, s.deps.CustomBypassPath
	provID, provName, routeID := "custom-local", "Custom Local Domains", req.RouteID
	if isBypass {
		targetPath, oppositePath = s.deps.CustomBypassPath, s.deps.CustomListPath
		provID, provName, routeID = "custom-bypass", "Custom Direct Bypass", 0
	} else if routeID == 0 {
		routeID = 1
	}

	if err := appendCustomLine(targetPath, entry); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Automatically remove conflicting opposite custom rule so switching unlock <-> bypass always works.
	if oppositePath != "" {
		_ = removeCustomLine(oppositePath, entry)
	}
	if err := s.deps.ConfigMgr.Update(func(c *config.AmnisConfig) error {
		for _, p := range c.ULM.Providers {
			if p.ID == provID {
				return nil
			}
		}
		c.ULM.Providers = append(c.ULM.Providers, config.ProviderConfig{ID: provID, Name: provName, URL: targetPath, RouteID: routeID})
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hotReloadULMLocal(r.Context())
	s.syncCustomIPSet(r.Context(), req.IPs, isBypass, routeID)
	writeJSON(w, http.StatusOK, map[string]any{jsonKeyStatus: jsonStatusOK, "entry": entry, "provider": provID})
}

func (s *Server) handleULMCustomDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Entry  string `json:"entry"`
		Action string `json:"action"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	targetPath := s.deps.CustomListPath
	if strings.EqualFold(strings.TrimSpace(req.Action), "bypass") {
		targetPath = s.deps.CustomBypassPath
	}
	if err := removeCustomLine(targetPath, req.Entry); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hotReloadULMLocal(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{jsonKeyStatus: jsonStatusOK})
}

func (s *Server) handleULMUpdate(w http.ResponseWriter, r *http.Request) {
	cat := catalog.MustLoad()
	cat.MigrateBuiltinProviderPaths(s.deps.ConfigMgr, s.log)

	updated := 0
	if s.deps.ULMFetcher != nil && s.deps.ConfigMgr != nil && s.deps.ConfigMgr.Get() != nil {
		var targetIDs []string
		for _, p := range s.deps.ConfigMgr.Get().ULM.Providers {
			if e, ok := cat.ByID(p.ID); ok && e.Kind == catalog.KindBuiltin {
				targetIDs = append(targetIDs, e.ID)
			}
		}
		if len(targetIDs) > 0 {
			n, err := cat.UpdateFromFeed(r.Context(), s.deps.ULMFetcher, "", targetIDs, nil)
			if err != nil {
				s.log.Warn("WebUI OTA catalog feed check failed", slog.Any(logger.KeyError, err))
				writeError(w, http.StatusBadGateway, err.Error())
				return
			}
			updated = n
		}
	}
	s.hotReloadULM(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{jsonKeyStatus: jsonStatusOK, "updated": updated})
}
