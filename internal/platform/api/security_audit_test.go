// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/updater"
)

const testAuditPass = "SecretPass123!"

func loginTestSession(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"password": testAuditPass})
	rec := doAPIReq(h, http.MethodPost, "/api/v1/auth/login", string(body), nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("loginTestSession failed: %d %s", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookieName {
			return c
		}
	}
	t.Fatal("loginTestSession: session cookie not set")
	return nil
}

func TestAPI_Security_ULMProviderInjectionBlocked(t *testing.T) {
	t.Parallel()

	srv, mgr := newTestAPIServer(t, testAuditPass)
	h := srv.Handler()
	cookie := loginTestSession(t, h)

	secretFile := filepath.Join(t.TempDir(), "vpn_secret.conf")
	if err := os.WriteFile(secretFile, []byte("PrivateKey = TOP_SECRET_KEY\n"), 0o600); err != nil {
		t.Fatalf("write secret file: %v", err)
	}

	// Attempt C-1: inject arbitrary user-* provider via PUT /api/v1/ulm/providers.
	body, _ := json.Marshal(map[string]any{
		"providers": []map[string]any{
			{"id": "user-pwn", "name": "Pwn", "url": secretFile, "route_id": 1},
		},
	})
	rec := doAPIReq(h, http.MethodPut, "/api/v1/ulm/providers", string(body), cookie, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting injected user-pwn provider, got %d: %s", rec.Code, rec.Body.String())
	}

	// Defense-in-depth: even if config already holds a poisoned URL for user-pwn, GET/PUT/DELETE must never touch secretFile.
	_ = mgr.Update(func(c *config.AmnisConfig) error {
		c.ULM.Providers = append(c.ULM.Providers, config.ProviderConfig{
			ID: "user-pwn", Name: "Pwn", URL: secretFile, RouteID: 1,
		})
		return nil
	})
	getRec := doAPIReq(h, http.MethodGet, "/api/v1/ulm/lists/user-pwn", "", cookie, false)
	if strings.Contains(getRec.Body.String(), "TOP_SECRET_KEY") {
		t.Fatalf("arbitrary file read leaked secretFile contents: %s", getRec.Body.String())
	}
	putRec := doAPIReq(h, http.MethodPut, "/api/v1/ulm/lists/user-pwn", `{"content":"evil.com"}`, cookie, true)
	if putRec.Code != http.StatusOK {
		t.Fatalf("expected safe rewrite inside userListsDir, got %d: %s", putRec.Code, putRec.Body.String())
	}
	raw, _ := os.ReadFile(secretFile)
	if !strings.Contains(string(raw), "TOP_SECRET_KEY") {
		t.Fatal("secretFile outside sandbox was modified!")
	}
	_ = doAPIReq(h, http.MethodDelete, "/api/v1/ulm/lists/user-pwn", "", cookie, true)
	if _, err := os.Stat(secretFile); err != nil {
		t.Fatalf("secretFile outside sandbox was deleted: %v", err)
	}
}

func TestAPI_Security_UpdateVersionValidationAndDowngrade(t *testing.T) {
	t.Parallel()

	srv, _ := newTestAPIServer(t, testAuditPass)
	srv.deps.Version = "v1.2.1"
	srv.deps.Updater = updater.NewService(&updater.Config{CurrentVersion: "v1.2.1"})
	h := srv.Handler()
	cookie := loginTestSession(t, h)

	for _, badVer := range []string{
		"v1/../../../../attacker/evil",
		"v1.2.2?foo=bar",
		"v1.2.0", // downgrade
		"v1.2.1", // same version
	} {
		payload, _ := json.Marshal(map[string]string{"version": badVer})
		rec := doAPIReq(h, http.MethodPost, "/api/v1/update/apply", string(payload), cookie, true)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("version %q: expected 400, got %d (%s)", badVer, rec.Code, rec.Body.String())
		}
	}
}

func TestAPI_Security_SetupEndpointsRejectOperationalSessionAndReuseToken(t *testing.T) {
	t.Parallel()

	srv, _ := newTestAPIServer(t, testAuditPass)
	h := srv.Handler()
	opCookie := loginTestSession(t, h)

	// H-4: operational session must be rejected on setup endpoints.
	if r := doAPIReq(h, http.MethodGet, "/api/v1/setup/audit", "", opCookie, false); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for operational session on /setup/audit, got %d", r.Code)
	}
	if r := doAPIReq(h, http.MethodPost, "/api/v1/setup/apply", `{"password":"HackedPassword1!"}`, opCookie, true); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for operational session on /setup/apply, got %d", r.Code)
	}

	// H-5: setup token must be single-use immediately on claim.
	tok, err := srv.Auth().IssueSetupToken()
	if err != nil {
		t.Fatalf("IssueSetupToken: %v", err)
	}
	body, _ := json.Marshal(map[string]string{"token": tok})
	if r := doAPIReq(h, http.MethodPost, "/api/v1/setup/claim", string(body), nil, true); r.Code != http.StatusOK {
		t.Fatalf("first claim failed: %d", r.Code)
	}
	if r := doAPIReq(h, http.MethodPost, "/api/v1/setup/claim", string(body), nil, true); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on second claim of one-time token, got %d", r.Code)
	}
}

func TestAPI_Security_HostGuardAndExpiredCookieSetupMode(t *testing.T) {
	t.Parallel()

	// H-6: DNS rebinding Host validation.
	for _, bad := range []string{"attacker.tld:9780", "evil.example.com", ""} {
		if isAllowedLANHost(bad, "192.168.1.1:9780") {
			t.Errorf("isAllowedLANHost(%q) = true, want false", bad)
		}
	}
	for _, good := range []string{"192.168.1.1:9780", "10.0.0.1:9780", "localhost:9780", "127.0.0.1:9780"} {
		if !isAllowedLANHost(good, "192.168.1.1:9780") {
			t.Errorf("isAllowedLANHost(%q) = false, want true", good)
		}
	}

	// M-2: expired cookie in SetupMode must still return setup_required and clear cookie.
	srv, _ := newTestAPIServer(t, "")
	srv.deps.SetupMode = true
	h := srv.Handler()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", http.NoBody)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "stale-expired-session"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode auth/me: %v", err)
	}
	if resp["mode"] != "setup_required" {
		t.Fatalf("mode = %v, want setup_required", resp["mode"])
	}
}

func TestAPI_Security_ExternalListWhitelistAndPreviewSSRF(t *testing.T) {
	t.Parallel()

	srv, _ := newTestAPIServer(t, testAuditPass)
	h := srv.Handler()
	cookie := loginTestSession(t, h)

	for _, badURL := range []string{
		"http://127.0.0.1:79/rci/show/version",
		"https://127.0.0.1/secret",
		"http://github.com/AmnisProject/amnis",
		"https://untrusted-attacker.example/list.txt",
	} {
		payload, _ := json.Marshal(map[string]string{"url": badURL})
		rec := doAPIReq(h, http.MethodPost, "/api/v1/ulm/lists/preview", string(payload), cookie, true)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("preview %q: expected 400, got %d (%s)", badURL, rec.Code, rec.Body.String())
		}
	}
}
