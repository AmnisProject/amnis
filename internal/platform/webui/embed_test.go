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
