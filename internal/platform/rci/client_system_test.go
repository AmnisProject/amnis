// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient_SystemMethods(t *testing.T) {
	t.Parallel()

	var saveMethod string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/show/version":
			_, _ = w.Write([]byte(`{"model": "KN-1011", "release": "5.01.C.5"}`))
		case "/system/configuration/save":
			saveMethod = r.Method
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	client := newTestClient(ts.URL)

	resp, err := client.GetVersion(context.Background())
	if err != nil || resp.Model != "KN-1011" {
		t.Fatalf("GetVersion failed: %+v err=%v", resp, err)
	}

	if err := client.Save(context.Background()); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if saveMethod != http.MethodPost {
		t.Errorf("Save used HTTP %s, want POST", saveMethod)
	}
}
