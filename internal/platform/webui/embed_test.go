// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler_ServesIndexAndSPAFallback(t *testing.T) {
	t.Parallel()

	h := Handler()

	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Amnis") {
		t.Fatalf("GET / failed: code=%d body=%q", rec.Code, rec.Body.String())
	}

	// Client-side route falls back to index.html.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/devices", http.NoBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("SPA fallback /devices failed: code=%d", rec.Code)
	}

	// /api/* unknown paths must NOT fall back to index.html.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/missing", http.NoBody))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown /api path, got %d", rec.Code)
	}

	// Missing /assets/* and file-extension paths MUST return 404 + Cache-Control: no-store
	// instead of 200 OK index.html (prevents PWA Service Worker cache poisoning after OTA, A-2).
	for _, missing := range []string{"/assets/index-OldHash.js", "/assets/style-dead.css", "/missing-icon.png"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, missing, http.NoBody))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for missing %s, got %d", missing, rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("expected Cache-Control: no-store for 404 %s, got %q", missing, cc)
		}
	}

	// Gzip negotiation serves pre-compressed index.html.gz when built.
	gzReq := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	gzReq.Header.Set("Accept-Encoding", "gzip")
	gzRec := httptest.NewRecorder()
	h.ServeHTTP(gzRec, gzReq)
	if gzRec.Code != http.StatusOK {
		t.Fatalf("GET / with gzip failed: code=%d", gzRec.Code)
	}

	// Non-GET/HEAD returns 405.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", http.NoBody))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST /, got %d", rec.Code)
	}
}

func TestSetAssetHeaders_PWAMimeAndCache(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		wantType  string
		wantCache string
	}{
		{"manifest.webmanifest", "application/manifest+json", "no-cache"},
		{"sw.js", "javascript", "no-cache"},
		{"icon-192.png", "image/png", "max-age=86400"},
		{"favicon.svg", "image/svg+xml", "max-age=86400"},
		{"assets/app.js", "javascript", "immutable"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		setAssetHeaders(rec, tc.name, false)
		if got := rec.Header().Get("Content-Type"); !strings.Contains(got, tc.wantType) {
			t.Errorf("%s Content-Type = %q, want substring %q", tc.name, got, tc.wantType)
		}
		if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, tc.wantCache) {
			t.Errorf("%s Cache-Control = %q, want substring %q", tc.name, got, tc.wantCache)
		}
	}
}
