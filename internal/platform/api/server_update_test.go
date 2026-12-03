package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/updater"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
)

func TestServer_SetupModePortFallback(t *testing.T) {
	t.Parallel()

	blocker, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen blocker: %v", err)
	}
	defer func() { _ = blocker.Close() }()

	srv, _ := newTestAPIServer(t, "")
	srv.deps.SetupMode = true
	srv.deps.BindAddrOverride = blocker.Addr().String()

	if startErr := srv.Start(context.Background()); startErr != nil {
		t.Fatalf("expected SetupMode port fallback to succeed, got: %v", startErr)
	}
	defer func() { _ = srv.Stop(context.Background()) }()

	if srv.ListenAddr() == blocker.Addr().String() {
		t.Fatalf("expected different fallback port than blocker %s", blocker.Addr().String())
	}
}

func TestAPI_SetupAuditAndExistingProfileReapply(t *testing.T) {
	t.Parallel()

	srv, mgr := newTestAPIServer(t, "existing-secret-123")
	mockRCI := rcitest.NewMockClient()
	mockRCI.GetInterfacesFunc = func(context.Context) ([]rci.InterfaceStatus, error) {
		return []rci.InterfaceStatus{
			{ID: "Bridge0", Type: "Bridge", Description: "Home network", Address: "192.168.1.1"},
			{ID: "Wireguard0", Type: "Wireguard", Description: "Amnezia-NL"},
		}, nil
	}
	srv.deps.RCI = mockRCI

	tok, err := srv.Auth().IssueSetupToken()
	if err != nil {
		t.Fatalf("IssueSetupToken: %v", err)
	}
	h := srv.Handler()

	claimBody, _ := json.Marshal(map[string]string{"token": tok})
	claimRec := doAPIReq(h, http.MethodPost, "/api/v1/setup/claim", string(claimBody), nil, true)
	if claimRec.Code != http.StatusOK {
		t.Fatalf("claim failed: %d %s", claimRec.Code, claimRec.Body.String())
	}
	setupCookie := claimRec.Result().Cookies()[0]

	auditRec := doAPIReq(h, http.MethodGet, "/api/v1/setup/audit", "", setupCookie, false)
	if auditRec.Code != http.StatusOK {
		t.Fatalf("audit failed: %d %s", auditRec.Code, auditRec.Body.String())
	}
	var auditResp struct {
		HasPassword bool               `json:"has_password"`
		Segments    []setupSegmentView `json:"segments"`
		Profiles    []vpnProfileView   `json:"profiles"`
	}
	if err := json.Unmarshal(auditRec.Body.Bytes(), &auditResp); err != nil {
		t.Fatalf("unmarshal audit: %v", err)
	}
	if !auditResp.HasPassword {
		t.Error("expected has_password=true for pre-configured WebUI")
	}
	if len(auditResp.Segments) != 1 || auditResp.Segments[0].Bridge != "br0" {
		t.Fatalf("unexpected segments: %+v", auditResp.Segments)
	}
	if len(auditResp.Profiles) != 1 || auditResp.Profiles[0].Name != "Wireguard0" || auditResp.Profiles[0].Source != "system" {
		t.Fatalf("unexpected profiles: %+v", auditResp.Profiles)
	}

	// Re-apply keeping existing password and selecting existing system Wireguard0 without vpn_raw.
	applyBody := `{"password":"","bridge":"br0","vpn_profile":"Wireguard0","ulm_providers":["amnis-ai-dev"],"disable_ipv6":true,"force_doh":true}`
	applyRec := doAPIReq(h, http.MethodPost, "/api/v1/setup/apply", applyBody, setupCookie, true)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("setup apply failed (%d): %s", applyRec.Code, applyRec.Body.String())
	}
	var applyResp struct {
		RedirectPort int `json:"redirect_port"`
	}
	if err := json.Unmarshal(applyRec.Body.Bytes(), &applyResp); err != nil || applyResp.RedirectPort == 0 {
		t.Fatalf("expected redirect_port in apply response, got: %s", applyRec.Body.String())
	}
	if !VerifyPassword(mgr.Get().WebUI.PasswordHash, "existing-secret-123") {
		t.Error("expected existing password hash preserved when password field left blank")
	}
	if len(mgr.Get().Connections) != 1 || mgr.Get().Connections[0].Profile != "Wireguard0" {
		t.Fatalf("unexpected connections after apply: %+v", mgr.Get().Connections)
	}
}

func TestAPI_UpdateCheckEndpoint(t *testing.T) {
	t.Parallel()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/repos/org/amnis/releases" {
			_, _ = w.Write([]byte(`[{"tag_name":"v0.59.0"}]`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(ts.Close)

	srv, _ := newTestAPIServer(t, "admin-password-1")
	srv.deps.Updater = updater.NewService(&updater.Config{
		CurrentVersion: "0.57.1",
		RepoURL:        ts.URL + "/org/amnis",
		HTTPClient:     ts.Client(),
	})
	h := srv.Handler()

	loginRec := doAPIReq(h, http.MethodPost, "/api/v1/auth/login", `{"password":"admin-password-1"}`, nil, true)
	sid := loginRec.Result().Cookies()[0]

	chkRec := doAPIReq(h, http.MethodGet, "/api/v1/update/check?force=1", "", sid, false)
	if chkRec.Code != http.StatusOK {
		t.Fatalf("update check failed (%d): %s", chkRec.Code, chkRec.Body.String())
	}
	var res updater.CheckResult
	if err := json.Unmarshal(chkRec.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal update check: %v", err)
	}
	if !res.Available || res.Latest != "v0.59.0" || res.Current != "0.57.1" {
		t.Fatalf("unexpected update check result: %+v", res)
	}
}
