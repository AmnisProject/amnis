// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
)

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	mode := "unauthenticated"
	isSetup := false
	hasPassword := false
	if s.deps.ConfigMgr != nil {
		if cfg := s.deps.ConfigMgr.Get(); cfg != nil && cfg.WebUI.PasswordHash != "" {
			hasPassword = true
		}
	}

	authenticated := false
	if c, err := r.Cookie(SessionCookieName); err == nil {
		if sess, ok := s.auth.ValidateSession(c.Value); ok {
			authenticated = true
			if sess.IsSetup {
				mode = "setup_session"
				isSetup = true
			} else {
				mode = "authenticated"
			}
		} else {
			clearSessionCookie(w)
		}
	}
	if !authenticated && (s.deps.SetupMode || (!hasPassword && s.auth.HasActiveSetupToken())) {
		mode = "setup_required"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"mode":         mode,
		"is_setup":     isSetup,
		"has_password": hasPassword,
		"setup_active": s.auth.HasActiveSetupToken(),
		"version":      s.deps.Version,
		"license":      platform.LicenseSPDX,
		"source_url":   platform.SourceURL,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.Allow(r.RemoteAddr) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts; try again in 1 minute")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	cfg := s.deps.ConfigMgr.Get()
	if cfg == nil || cfg.WebUI.PasswordHash == "" {
		writeError(w, http.StatusConflict, "webui password not configured; run 'amnis webui passwd'")
		return
	}
	if !VerifyPassword(cfg.WebUI.PasswordHash, req.Password) {
		writeError(w, http.StatusUnauthorized, "invalid password")
		return
	}

	ttl := time.Duration(cfg.WebUI.EffectiveSessionTTLHours()) * time.Hour
	sess, err := s.auth.CreateSession(ttl)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	setSessionCookie(w, &sess)
	writeJSON(w, http.StatusOK, map[string]any{jsonKeyStatus: jsonStatusOK, "expires_at": sess.ExpiresAt})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookieName); err == nil {
		s.auth.RevokeSession(c.Value)
	}
	clearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]string{jsonKeyStatus: jsonStatusOK})
}

func (s *Server) handleAuthPassword(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.Allow(r.RemoteAddr) {
		writeError(w, http.StatusTooManyRequests, "too many password change attempts; try again in 1 minute")
		return
	}
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg := s.deps.ConfigMgr.Get()
	if cfg == nil || !VerifyPassword(cfg.WebUI.PasswordHash, req.CurrentPassword) {
		writeError(w, http.StatusUnauthorized, "current password is incorrect")
		return
	}
	hash, err := HashPassword(req.NewPassword)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if uErr := s.deps.ConfigMgr.Update(func(c *config.AmnisConfig) error {
		c.WebUI.PasswordHash = hash
		return nil
	}); uErr != nil {
		writeError(w, http.StatusInternalServerError, uErr.Error())
		return
	}

	s.auth.RevokeAll()
	ttl := time.Duration(cfg.WebUI.EffectiveSessionTTLHours()) * time.Hour
	sess, err := s.auth.CreateSession(ttl)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "password updated but failed to create new session")
		return
	}
	setSessionCookie(w, &sess)
	writeJSON(w, http.StatusOK, map[string]string{jsonKeyStatus: jsonStatusOK})
}
