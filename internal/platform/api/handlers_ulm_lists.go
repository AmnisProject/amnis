// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
)

const maxLocalListBytes = 512 * 1024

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

func (s *Server) writeUserListContent(id, raw string) (string, error) {
	if len(raw) > maxLocalListBytes {
		return "", errors.New("local list exceeds 512 KB limit")
	}
	listPath, err := s.safeUserListPath(id)
	if err != nil {
		return "", err
	}
	body := strings.TrimSpace(raw)
	if body != "" {
		body += "\n"
	}
	return listPath, atomicfs.WriteFile(listPath, []byte(body), 0o644)
}

func (s *Server) handleULMListCreate(w http.ResponseWriter, r *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	var req struct {
		Name     string   `json:"name"`
		Kind     string   `json:"kind"` // "local" | "url"
		URL      string   `json:"url"`
		Content  string   `json:"content"`
		RouteID  uint32   `json:"route_id"`
		Bypass   bool     `json:"bypass"`
		Category string   `json:"category"`
		Tags     []string `json:"tags"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "list name is required")
		return
	}
	routeID := req.RouteID
	if req.Bypass {
		routeID = 0
	} else if routeID == 0 {
		routeID = 1
	}

	slug := sanitizeListSlug(name)
	tags := normalizeListTags(req.Tags, req.Category)
	var prov config.ProviderConfig
	switch strings.ToLower(strings.TrimSpace(req.Kind)) {
	case "url":
		resolved, err := validateExternalListURL(req.URL)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		prov = config.ProviderConfig{ID: "ext-" + slug, Name: name, URL: resolved, RouteID: routeID, Tags: tags}
	case "local", "":
		id := "user-" + slug
		listPath, err := s.writeUserListContent(id, req.Content)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		prov = config.ProviderConfig{ID: id, Name: name, URL: listPath, RouteID: routeID, Tags: tags}
	default:
		writeError(w, http.StatusBadRequest, "invalid kind (expected local|url)")
		return
	}

	if err := s.deps.ConfigMgr.Update(func(c *config.AmnisConfig) error {
		for i, existing := range c.ULM.Providers {
			if existing.ID == prov.ID {
				c.ULM.Providers[i] = prov
				return nil
			}
		}
		c.ULM.Providers = append(c.ULM.Providers, prov)
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.hotReloadULM(r.Context())
	writeJSON(w, http.StatusCreated, map[string]any{jsonKeyStatus: jsonStatusOK, "provider": prov})
}

func (s *Server) handleULMListGet(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if !isUserOrExternalProvider(id) || s.deps.ConfigMgr == nil {
		writeError(w, http.StatusNotFound, "list not found")
		return
	}
	var found *config.ProviderConfig
	if cfg := s.deps.ConfigMgr.Get(); cfg != nil {
		for i := range cfg.ULM.Providers {
			if cfg.ULM.Providers[i].ID == id {
				p := cfg.ULM.Providers[i]
				found = &p
				break
			}
		}
	}
	if found == nil {
		writeError(w, http.StatusNotFound, "list not found")
		return
	}
	content := ""
	if strings.HasPrefix(id, "user-") {
		listPath, pathErr := s.safeUserListPath(id)
		if pathErr != nil {
			writeError(w, http.StatusBadRequest, pathErr.Error())
			return
		}
		if raw, err := os.ReadFile(listPath); err == nil {
			content = string(raw)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"provider": found, "content": content})
}

func (s *Server) handleULMListUpdate(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if !isUserOrExternalProvider(id) || s.deps.ConfigMgr == nil {
		writeError(w, http.StatusNotFound, "list not found")
		return
	}
	var req struct {
		Name     string   `json:"name"`
		URL      string   `json:"url"`
		Content  string   `json:"content"`
		Bypass   bool     `json:"bypass"`
		Category *string  `json:"category"`
		Tags     []string `json:"tags"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var updated config.ProviderConfig
	if err := s.deps.ConfigMgr.Update(func(c *config.AmnisConfig) error {
		for i := range c.ULM.Providers {
			if c.ULM.Providers[i].ID != id {
				continue
			}
			if n := strings.TrimSpace(req.Name); n != "" {
				c.ULM.Providers[i].Name = n
			}
			if req.Category != nil || req.Tags != nil {
				cat := ""
				if req.Category != nil {
					cat = *req.Category
				}
				c.ULM.Providers[i].Tags = normalizeListTags(req.Tags, cat)
			}
			if req.Bypass {
				c.ULM.Providers[i].RouteID = 0
			} else if c.ULM.Providers[i].RouteID == 0 {
				c.ULM.Providers[i].RouteID = 1
			}
			if strings.HasPrefix(id, "ext-") && strings.TrimSpace(req.URL) != "" {
				resolved, err := validateExternalListURL(req.URL)
				if err != nil {
					return err
				}
				c.ULM.Providers[i].URL = resolved
			}
			if strings.HasPrefix(id, "user-") {
				listPath, err := s.writeUserListContent(id, req.Content)
				if err != nil {
					return err
				}
				c.ULM.Providers[i].URL = listPath
			}
			updated = c.ULM.Providers[i]
			return nil
		}
		return fmt.Errorf("list %q not found", id)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.hotReloadULM(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{jsonKeyStatus: jsonStatusOK, "provider": updated})
}

func (s *Server) handleULMListDelete(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if !isUserOrExternalProvider(id) || s.deps.ConfigMgr == nil {
		writeError(w, http.StatusBadRequest, "only user or external lists can be deleted")
		return
	}
	var removePath string
	if strings.HasPrefix(id, "user-") {
		var pathErr error
		if removePath, pathErr = s.safeUserListPath(id); pathErr != nil {
			writeError(w, http.StatusBadRequest, pathErr.Error())
			return
		}
	}
	if err := s.deps.ConfigMgr.Update(func(c *config.AmnisConfig) error {
		kept := make([]config.ProviderConfig, 0, len(c.ULM.Providers))
		for _, p := range c.ULM.Providers {
			if p.ID == id {
				continue
			}
			kept = append(kept, p)
		}
		c.ULM.Providers = kept
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if removePath != "" {
		_ = os.Remove(removePath)
	}
	s.hotReloadULM(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{jsonKeyStatus: jsonStatusOK})
}
