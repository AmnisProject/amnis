// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
)

func TestAPI_VPNFailoverGetAndPut(t *testing.T) {
	t.Parallel()

	srv, mgr := newTestAPIServer(t, "test-pass-123")
	srv.deps.FailoverState = func() *vpn.FailoverState {
		return &vpn.FailoverState{
			Enabled:        true,
			Mode:           config.FailoverModeBoth,
			ActiveKind:     "relay_fallback",
			FailoverActive: true,
			SwitchCount:    1,
		}
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		c.Connections = []config.ActiveConnection{{
			ID:      "default",
			Profile: "main.conf",
			RouteID: 1,
			Enabled: true,
			Relay:   &config.RelayConfig{Enabled: false, Host: "198.51.100.50", Port: 443},
		}}
		return nil
	}); err != nil {
		t.Fatalf("seed conn: %v", err)
	}

	h := srv.Handler()
	loginRec := doAPIReq(h, http.MethodPost, "/api/v1/auth/login", `{"password":"test-pass-123"}`, nil, true)
	if loginRec.Code != http.StatusOK || len(loginRec.Result().Cookies()) == 0 {
		t.Fatalf("login failed: %d", loginRec.Code)
	}
	cookie := loginRec.Result().Cookies()[0]

	// Invalid mode rejected.
	badRec := doAPIReq(h, http.MethodPut, "/api/v1/vpn/failover", `{"enabled":true,"mode":"bogus"}`, cookie, true)
	if badRec.Code != http.StatusBadRequest || !strings.Contains(badRec.Body.String(), "invalid failover mode") {
		t.Fatalf("expected 400 invalid mode, got %d %s", badRec.Code, badRec.Body.String())
	}

	// Valid PUT persists FailoverConfig.
	putRec := doAPIReq(h, http.MethodPut, "/api/v1/vpn/failover",
		`{"enabled":true,"mode":"both","backup_profile":"backup.conf","fail_threshold":3,"cooldown_sec":120,"auto_failback":true}`,
		cookie, true)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT failover failed: %d %s", putRec.Code, putRec.Body.String())
	}

	fo := mgr.Get().Connections[0].Failover
	if fo == nil || !fo.Enabled || fo.Mode != config.FailoverModeBoth || fo.BackupProfile != "backup.conf" || !fo.AutoFailback {
		t.Fatalf("unexpected persisted failover config: %+v", fo)
	}

	// GET returns both persisted config and live FailoverState.
	getRec := doAPIReq(h, http.MethodGet, "/api/v1/vpn/failover", "", cookie, false)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET failover failed: %d", getRec.Code)
	}
	var payload struct {
		Config config.FailoverConfig `json:"config"`
		State  *vpn.FailoverState    `json:"state"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal GET: %v", err)
	}
	if !payload.Config.Enabled || payload.State == nil || !payload.State.FailoverActive || payload.State.ActiveKind != "relay_fallback" {
		t.Fatalf("unexpected GET failover payload: %+v", payload)
	}
}
