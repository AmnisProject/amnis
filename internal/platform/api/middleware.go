// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	csrfHeaderName = "X-Amnis-CSRF"
	jsonKeyStatus  = "status"
	jsonStatusOK   = "ok"
	maxBodyBytes   = 640 * 1024
	rateLimitMax   = 5
	rateLimitWin   = time.Minute
	rateLimitCap   = 64
)

type sessionCtxKey struct{}

// rateLimiter enforces a bounded per-IP sliding window limit on auth/setup endpoints.
type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
	nowFunc func() time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{
		buckets: make(map[string][]time.Time),
		nowFunc: time.Now,
	}
}

func (rl *rateLimiter) Allow(remoteAddr string) bool {
	ip := clientIPFromAddr(remoteAddr)
	now := rl.nowFunc()
	cutoff := now.Add(-rateLimitWin)

	rl.mu.Lock()
	defer rl.mu.Unlock()

	if _, exists := rl.buckets[ip]; !exists && len(rl.buckets) >= rateLimitCap {
		for k, times := range rl.buckets {
			if len(times) == 0 || times[len(times)-1].Before(cutoff) {
				delete(rl.buckets, k)
			}
		}
		if len(rl.buckets) >= rateLimitCap {
			// Fail-closed under bucket exhaustion so an attacker cannot evict active IP limits.
			return false
		}
	}

	recent := rl.buckets[ip][:0]
	for _, ts := range rl.buckets[ip] {
		if ts.After(cutoff) {
			recent = append(recent, ts)
		}
	}
	if len(recent) >= rateLimitMax {
		rl.buckets[ip] = recent
		return false
	}
	rl.buckets[ip] = append(recent, now)
	return true
}

func clientIPFromAddr(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		host = addr
	}
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
	}
	return host
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:")
		next.ServeHTTP(w, r)
	})
}

func withCSRFGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get(csrfHeaderName) != "1" {
			writeError(w, http.StatusForbidden, "missing CSRF header")
			return
		}
		if sfs := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); sfs != "" && sfs != "same-origin" && sfs != "none" {
			writeError(w, http.StatusForbidden, "cross-site request rejected")
			return
		}
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !strings.EqualFold(u.Host, r.Host) {
				writeError(w, http.StatusForbidden, "origin mismatch")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withHostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		listenAddr := s.ListenAddr()
		if listenAddr != "" && !isAllowedLANHost(r.Host, listenAddr) {
			writeError(w, http.StatusMisdirectedRequest, "untrusted Host header")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isAllowedLANHost(reqHost, listenAddr string) bool {
	if reqHost == "" {
		return false
	}
	host := reqHost
	if h, _, err := net.SplitHostPort(reqHost); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]")
	if host == "" {
		return false
	}
	if lh, _, err := net.SplitHostPort(listenAddr); err == nil {
		if strings.EqualFold(host, strings.Trim(lh, "[]")) {
			return true
		}
	}
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
	}
	return false
}

func (s *Server) requireAuth(setupOnly bool, fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(SessionCookieName)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		sess, ok := s.auth.ValidateSession(c.Value)
		if !ok {
			clearSessionCookie(w)
			writeError(w, http.StatusUnauthorized, "session expired")
			return
		}
		if sess.IsSetup && !setupOnly {
			writeError(w, http.StatusForbidden, "setup session cannot access operational endpoints")
			return
		}
		if !sess.IsSetup && setupOnly {
			writeError(w, http.StatusForbidden, "setup endpoints require an active setup session")
			return
		}
		ctx := context.WithValue(r.Context(), sessionCtxKey{}, sess)
		fn(w, r.WithContext(ctx))
	}
}

func setSessionCookie(w http.ResponseWriter, sess *Session) {
	//nolint:gosec // G124: LAN-only HTTP WebUI on router bridge cannot require TLS Secure cookie
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    sess.ID,
		Path:     "/",
		Expires:  sess.ExpiresAt,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	//nolint:gosec // G124: LAN-only HTTP WebUI on router bridge cannot require TLS Secure cookie
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("empty JSON body")
		}
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON data")
	}
	return nil
}
