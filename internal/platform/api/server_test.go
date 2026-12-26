// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
)

type fakePlatformController struct {
	segments []SetupSegment
	tunnels  []SystemTunnelInfo
}

func (f *fakePlatformController) DeviceInfo(context.Context) PlatformDeviceInfo {
	return PlatformDeviceInfo{Model: "TestRouter", OSRelease: "5.2.0", NativeSupported: true, AWGMode: "native-3.1"}
}

func (f *fakePlatformController) AuditReport(context.Context) any {
	return nil
}

func (f *fakePlatformController) ListLANSegments(context.Context) []SetupSegment {
	return f.segments
}

func (f *fakePlatformController) ListSystemTunnels(context.Context) []SystemTunnelInfo {
	return f.tunnels
}

func (f *fakePlatformController) ApplySystemRelay(_ context.Context, _ string, _, next *config.RelayConfig) (*config.RelayConfig, error) {
	return next, nil
}

func (f *fakePlatformController) ProvisionSplitWiFi(context.Context, SplitWiFiSpec) (string, error) {
	return "Bridge2", nil
}

func (f *fakePlatformController) ApplyDNSPlatformSettings(context.Context, bool, bool, string, []string) {
}

func newTestAPIServer(t *testing.T, withPassword string) (*Server, *config.Manager) {
	t.Helper()
	tmp := t.TempDir()
	log := logger.NewDiscard()

	mgr := config.NewManager(log).WithPath(filepath.Join(tmp, "amnis.json"))
	if _, err := mgr.Load(""); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if withPassword != "" {
		hash, err := HashPassword(withPassword)
		if err != nil {
			t.Fatalf("HashPassword: %v", err)
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			c.Payload.VPNProfilesDir = filepath.Join(tmp, "vpn")
			c.WebUI.Enabled = true
			c.WebUI.PasswordHash = hash
			return nil
		}); err != nil {
			t.Fatalf("Update: %v", err)
		}
	}

	hub := telemetry.NewHub(log)
	hub.EnableHistory(16)
	hub.Refresh(context.Background())

	devTracker := devices.NewTracker(nil, nil, log)
	setupSvc := setup.NewService(setup.Deps{
		ConfigMgr:   mgr,
		EnvPath:     filepath.Join(tmp, "amnis.env"),
		InstallHook: func(context.Context, setup.HookSpec) error { return nil },
		DeployInit:  func(context.Context) error { return nil },
		SyncBuiltin: func(context.Context, string) error { return nil },
	})

	srv := NewServer(&Deps{
		ConfigMgr:        mgr,
		Hub:              hub,
		DevTracker:       devTracker,
		Platform:         &fakePlatformController{},
		NetMgr:           netstacktest.NewMockManager(),
		SetupSvc:         setupSvc,
		CustomListPath:   filepath.Join(tmp, "custom_domains.list"),
		CustomBypassPath: filepath.Join(tmp, "custom_bypass.list"),
		PIDFile:          filepath.Join(tmp, "amnis.pid"),
		Version:          "test-9b",
		Log:              log,
	})
	return srv, mgr
}

func doAPIReq(h http.Handler, method, path, body string, cookie *http.Cookie, csrf bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "192.168.1.1:9780"
	req.RemoteAddr = "192.168.1.50:54321"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set(csrfHeaderName, "1")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAPI_AuthCSRFAndRateLimit(t *testing.T) {
	t.Parallel()

	srv, _ := newTestAPIServer(t, "correct-horse-battery")
	h := srv.Handler()

	// Unauthenticated status rejected.
	if rec := doAPIReq(h, http.MethodGet, "/api/v1/status", "", nil, false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// Missing CSRF header rejected on POST.
	if rec := doAPIReq(h, http.MethodPost, "/api/v1/auth/login", `{"password":"wrong"}`, nil, false); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF header, got %d", rec.Code)
	}

	// Valid login issues HttpOnly SameSite=Strict cookie.
	rec := doAPIReq(h, http.MethodPost, "/api/v1/auth/login", `{"password":"correct-horse-battery"}`, nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 login, got %d: %s", rec.Code, rec.Body.String())
	}
	var sid *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookieName {
			sid = c
		}
	}
	if sid == nil || !sid.HttpOnly || sid.SameSite != http.SameSiteStrictMode {
		t.Fatalf("expected HttpOnly SameSite=Strict cookie, got %+v", sid)
	}

	// Authenticated status & metrics history succeed.
	if rec := doAPIReq(h, http.MethodGet, "/api/v1/status", "", sid, false); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 status, got %d", rec.Code)
	}
	if rec := doAPIReq(h, http.MethodGet, "/api/v1/metrics/history", "", sid, false); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 metrics history, got %d", rec.Code)
	}

	// Rate limit triggers after 5 attempts from same IP (1 already used above -> 4 more allowed, 6th gets 429).
	for range 4 {
		r := doAPIReq(h, http.MethodPost, "/api/v1/auth/login", `{"password":"wrong"}`, nil, true)
		if r.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 wrong password, got %d", r.Code)
		}
	}
	if r := doAPIReq(h, http.MethodPost, "/api/v1/auth/login", `{"password":"wrong"}`, nil, true); r.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 rate limited, got %d", r.Code)
	}
}

func TestAPI_SetupTokenOneTimeFlow(t *testing.T) {
	t.Parallel()

	srv, mgr := newTestAPIServer(t, "")
	tok, err := srv.Auth().IssueSetupToken()
	if err != nil {
		t.Fatalf("IssueSetupToken: %v", err)
	}
	h := srv.Handler()

	// Claim token.
	claimBody, _ := json.Marshal(map[string]string{"token": tok})
	rec := doAPIReq(h, http.MethodPost, "/api/v1/setup/claim", string(claimBody), nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("claim failed (%d): %s", rec.Code, rec.Body.String())
	}
	setupCookie := rec.Result().Cookies()[0]

	// Setup session must NOT access operational /api/v1/status.
	if r := doAPIReq(h, http.MethodGet, "/api/v1/status", "", setupCookie, false); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for setup session on /status, got %d", r.Code)
	}

	// Apply setup -> persists password hash, enables WebUI, burns token, upgrades cookie.
	applyBody := `{"password":"router-admin-2026","bridge":"Bridge0","ulm_providers":["amnis-ai-dev"],"disable_ipv6":true,"force_doh":true}`
	rec = doAPIReq(h, http.MethodPost, "/api/v1/setup/apply", applyBody, setupCookie, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup apply failed (%d): %s", rec.Code, rec.Body.String())
	}
	if !mgr.Get().WebUI.Enabled || !VerifyPassword(mgr.Get().WebUI.PasswordHash, "router-admin-2026") {
		t.Fatal("expected WebUI enabled with valid bcrypt hash after setup apply")
	}

	// Token is burned: second claim must fail.
	if r := doAPIReq(h, http.MethodPost, "/api/v1/setup/claim", string(claimBody), nil, true); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected burned token rejected with 401, got %d", r.Code)
	}
}

func TestAPI_OperationalEndpointsAndDNSInspector(t *testing.T) {
	t.Parallel()

	srv, mgr := newTestAPIServer(t, "admin-password-1")
	h := srv.Handler()

	loginRec := doAPIReq(h, http.MethodPost, "/api/v1/auth/login", `{"password":"admin-password-1"}`, nil, true)
	sid := loginRec.Result().Cookies()[0]

	// Publish a DNS event and verify /api/v1/dns/recent.
	srv.Broker().PublishDNS(&dns.QueryEvent{ClientIP: "192.168.1.42", Domain: "chatgpt.com", Status: "HIT", RouteID: 1})
	recentRec := doAPIReq(h, http.MethodGet, "/api/v1/dns/recent", "", sid, false)
	if recentRec.Code != http.StatusOK || !bytes.Contains(recentRec.Body.Bytes(), []byte("chatgpt.com")) {
		t.Fatalf("unexpected dns recent response: %d %s", recentRec.Code, recentRec.Body.String())
	}

	// 1-Click Domain Fixer (unlock + bypass + mutual conflict removal).
	fixRec := doAPIReq(h, http.MethodPost, "/api/v1/ulm/custom", `{"entry":"claude.ai","action":"unlock","route_id":1,"ips":["198.51.100.7"]}`, sid, true)
	if fixRec.Code != http.StatusOK {
		t.Fatalf("1-click unlock failed: %d %s", fixRec.Code, fixRec.Body.String())
	}
	bypassRec := doAPIReq(h, http.MethodPost, "/api/v1/ulm/custom", `{"entry":"claude.ai","action":"bypass","ips":["198.51.100.7"]}`, sid, true)
	if bypassRec.Code != http.StatusOK {
		t.Fatalf("1-click bypass failed: %d %s", bypassRec.Code, bypassRec.Body.String())
	}
	catRec := doAPIReq(h, http.MethodGet, "/api/v1/ulm/catalog", "", sid, false)
	if catRec.Code != http.StatusOK || !bytes.Contains(catRec.Body.Bytes(), []byte(`"custom_bypass":["claude.ai"]`)) || bytes.Contains(catRec.Body.Bytes(), []byte(`"custom_unlock":["claude.ai"]`)) {
		t.Fatalf("expected claude.ai moved cleanly from custom_unlock to custom_bypass, got: %s", catRec.Body.String())
	}

	// Set per-device policy.
	devRec := doAPIReq(h, http.MethodPut, "/api/v1/devices/AA:BB:CC:DD:EE:01", `{"mode":"full_vpn","route_id":2,"name":"AppleTV"}`, sid, true)
	if devRec.Code != http.StatusOK {
		t.Fatalf("device set failed: %d %s", devRec.Code, devRec.Body.String())
	}
	devs := mgr.Get().Devices
	if len(devs) != 1 || devs[0].MAC != "aa:bb:cc:dd:ee:01" || devs[0].RouteID != 2 {
		t.Fatalf("unexpected persisted device policy: %+v", devs)
	}

	// DNS settings GET + PUT.
	dnsGet := doAPIReq(h, http.MethodGet, "/api/v1/dns/config", "", sid, false)
	if dnsGet.Code != http.StatusOK || !bytes.Contains(dnsGet.Body.Bytes(), []byte("force_doh")) {
		t.Fatalf("GET /api/v1/dns/config failed: %d %s", dnsGet.Code, dnsGet.Body.String())
	}
	dnsPutBody := `{"disable_ipv6":false,"force_doh":true,"allow_plaintext_fallback":true,"local_upstream":"192.168.1.53:53","upstreams":[{"name":"Cloudflare","url":"https://1.1.1.1/dns-query"}]}`
	dnsPut := doAPIReq(h, http.MethodPut, "/api/v1/dns/config", dnsPutBody, sid, true)
	if dnsPut.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/dns/config failed: %d %s", dnsPut.Code, dnsPut.Body.String())
	}
	updatedCfg := mgr.Get()
	if updatedCfg.Network.DisableIPv6 || !updatedCfg.DNS.AllowPlaintextFallback || updatedCfg.DNS.LocalUpstream != "192.168.1.53:53" {
		t.Fatalf("unexpected persisted DNS config: %+v", updatedCfg.DNS)
	}
}
