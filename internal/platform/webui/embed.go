// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package webui serves the embedded Svelte 5 SPA assets with pre-compressed gzip support
// and SPA history fallback. Zero assets are read or served when webui.enabled is false.
package webui

import (
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var embeddedFS embed.FS

const fallbackIndexHTML = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Amnis WebUI</title></head><body>Amnis Control API is running. Run <code>task web:build</code> to bundle the Svelte 5 UI. <p>Licensed under GNU AGPL-3.0-only · <a href="https://github.com/AmnisProject/amnis">Corresponding Source</a></p></body></html>`

// Handler returns an HTTP handler serving embedded static files with gzip negotiation and SPA fallback.
func Handler() http.Handler {
	sub, err := fs.Sub(embeddedFS, "dist")
	if err != nil {
		return http.NotFoundHandler()
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if clean == "" || clean == "." {
			clean = "index.html"
		}

		if serveAsset(w, r, sub, clean) {
			return
		}
		// Never return index.html for missing /api/, /assets/, or file-extension paths
		// (prevents PWA Service Worker cache poisoning after OTA upgrades).
		if strings.HasPrefix(clean, "api/") || strings.HasPrefix(clean, "assets/") || (path.Ext(clean) != "" && clean != "index.html") {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		// SPA client-side route fallback.
		if serveAsset(w, r, sub, "index.html") {
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte(fallbackIndexHTML))
		}
	})
}

func serveAsset(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string) bool {
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		if gzData, err := fs.ReadFile(fsys, name+".gz"); err == nil {
			setAssetHeaders(w, name, true)
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_, _ = w.Write(gzData) //nolint:gosec // G705: serves static compile-time embed.FS asset
			}
			return true
		}
	}
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return false
	}
	setAssetHeaders(w, name, false)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data) //nolint:gosec // G705: serves static compile-time embed.FS asset
	}
	return true
}

func setAssetHeaders(w http.ResponseWriter, name string, gzipped bool) {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".webmanifest":
		w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	default:
		if ctype := mime.TypeByExtension(ext); ctype != "" {
			w.Header().Set("Content-Type", ctype)
		} else {
			w.Header().Set("Content-Type", "application/octet-stream")
		}
	}
	if gzipped {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
	}
	switch {
	case strings.HasPrefix(name, "assets/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case ext == ".png" || ext == ".svg":
		w.Header().Set("Cache-Control", "public, max-age=86400")
	default:
		w.Header().Set("Cache-Control", "no-cache")
	}
}
