package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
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
	resolved := make([]config.ProviderConfig, 0, len(req.Providers))
	for _, p := range req.Providers {
		id := strings.TrimSpace(p.ID)
		if id == "" {
			continue
		}
		if entry, ok := cat.ByID(id); ok {
			if p.Name == "" {
				p.Name = entry.Name
			}
			if p.URL == "" {
				p.URL = entry.EffectiveSource()
			}
		}
		if p.URL == "" {
			writeError(w, http.StatusBadRequest, "provider "+id+" requires url")
			return
		}
		resolved = append(resolved, p)
	}

	if err := s.deps.ConfigMgr.Update(func(c *config.AmnisConfig) error {
		seen := make(map[string]bool, len(resolved))
		for _, p := range resolved {
			seen[p.ID] = true
		}
		for _, existing := range c.ULM.Providers {
			if (existing.ID == "custom-local" || existing.ID == "custom-bypass" || isUserOrExternalProvider(existing.ID)) && !seen[existing.ID] {
				resolved = append(resolved, existing)
			}
		}
		c.ULM.Providers = resolved
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	cat.SyncConfigured(r.Context(), resolved, s.log)
	s.hotReloadULM(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{jsonKeyStatus: jsonStatusOK, "count": len(resolved)})
}

func (s *Server) handleULMCustomAdd(w http.ResponseWriter, r *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	var req struct {
		Entry   string `json:"entry"`
		Action  string `json:"action"` // "unlock" | "bypass"
		RouteID uint32 `json:"route_id"`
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

	targetPath := s.deps.CustomListPath
	provID := "custom-local"
	provName := "Custom Local Domains"
	routeID := req.RouteID
	if strings.EqualFold(strings.TrimSpace(req.Action), "bypass") {
		targetPath = s.deps.CustomBypassPath
		provID = "custom-bypass"
		provName = "Custom Direct Bypass"
		routeID = 0
	} else if routeID == 0 {
		routeID = 1
	}

	if err := appendCustomLine(targetPath, entry); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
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
	s.hotReloadULM(r.Context())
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
	s.hotReloadULM(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{jsonKeyStatus: jsonStatusOK})
}

func (s *Server) handleULMUpdate(w http.ResponseWriter, r *http.Request) {
	s.hotReloadULM(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{jsonKeyStatus: jsonStatusOK})
}

func (s *Server) hotReloadULM(parent context.Context) {
	if s.deps.ULMCoord == nil || s.deps.ConfigMgr == nil {
		return
	}
	cfg := s.deps.ConfigMgr.Get()
	if cfg == nil {
		return
	}
	provs := make([]*ulm.Provider, 0, len(cfg.ULM.Providers))
	for _, pc := range cfg.ULM.Providers {
		provs = append(provs, &ulm.Provider{ID: pc.ID, Name: pc.Name, URL: pc.URL, RouteID: ulm.RouteID(pc.RouteID), Tags: pc.Tags})
	}
	s.deps.ULMCoord.ReplaceProviders(provs)
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	_ = s.deps.ULMCoord.RefreshAll(ctx, func() ulm.Engine { return ulm.NewRadixEngine(s.log.Logger) })
}
