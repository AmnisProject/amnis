// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package api implements the optional LAN-only Control API (REST JSON + SSE)
// for Amnis using Go stdlib net/http, bcrypt password auth, CSRF guards, and one-time setup tokens.
package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	// SessionCookieName is the HttpOnly SameSite=Strict cookie carrying the session token.
	SessionCookieName = "amnis_sid"

	bcryptCost      = 10
	minPasswordLen  = 8
	maxPasswordLen  = 72
	maxSessions     = 16
	setupTokenTTL   = 30 * time.Minute
	setupSessionTTL = 30 * time.Minute
)

// Session represents an authenticated Control API session.
type Session struct {
	ID        string
	IsSetup   bool
	ExpiresAt time.Time
}

// HashPassword validates length bounds and hashes password using bcrypt (cost 10, ~4 KB RAM for MIPS32 safety).
func HashPassword(password string) (string, error) {
	if len(password) < minPasswordLen {
		return "", fmt.Errorf("password must be at least %d characters", minPasswordLen)
	}
	if len(password) > maxPasswordLen {
		return "", fmt.Errorf("password must be at most %d characters", maxPasswordLen)
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return "", fmt.Errorf("bcrypt hash failed: %w", err)
	}
	return string(h), nil
}

// VerifyPassword checks password against a stored bcrypt hash in constant time.
func VerifyPassword(hash, password string) bool {
	if strings.TrimSpace(hash) == "" || password == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// AuthManager coordinates bounded in-memory sessions and the one-time WebUI setup token.
type AuthManager struct {
	mu           sync.Mutex
	sessions     map[string]Session
	setupToken   string
	setupExpires time.Time
	nowFunc      func() time.Time
}

// NewAuthManager initializes an empty AuthManager.
func NewAuthManager() *AuthManager {
	return &AuthManager{
		sessions: make(map[string]Session),
		nowFunc:  time.Now,
	}
}

func (a *AuthManager) now() time.Time {
	if a.nowFunc != nil {
		return a.nowFunc()
	}
	return time.Now()
}

// IssueSetupToken generates a fresh 256-bit one-time setup token valid for 30 minutes.
func (a *AuthManager) IssueSetupToken() (string, error) {
	tok, err := randomToken(32)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	a.setupToken = tok
	a.setupExpires = a.now().Add(setupTokenTTL)
	a.mu.Unlock()
	return tok, nil
}

// HasActiveSetupToken reports whether a valid one-time setup token is currently pending.
func (a *AuthManager) HasActiveSetupToken() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.setupToken != "" && a.now().Before(a.setupExpires)
}

// ClaimSetupToken verifies candidate in constant time and issues a temporary setup-only session.
func (a *AuthManager) ClaimSetupToken(candidate string) (Session, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.setupToken == "" || !a.now().Before(a.setupExpires) {
		a.setupToken = ""
		return Session{}, false
	}
	if subtle.ConstantTimeCompare([]byte(a.setupToken), []byte(strings.TrimSpace(candidate))) != 1 {
		return Session{}, false
	}

	sid, err := randomToken(32)
	if err != nil {
		return Session{}, false
	}
	// Consume one-time token immediately on first successful claim.
	a.setupToken = ""
	a.setupExpires = time.Time{}
	a.pruneLocked()
	sess := Session{
		ID:        sid,
		IsSetup:   true,
		ExpiresAt: a.now().Add(setupSessionTTL),
	}
	a.insertSessionLocked(sess)
	return sess, true
}

// ConsumeSetup invalidates the one-time setup token and revokes all temporary setup sessions.
func (a *AuthManager) ConsumeSetup() {
	a.mu.Lock()
	a.setupToken = ""
	a.setupExpires = time.Time{}
	for id, s := range a.sessions {
		if s.IsSetup {
			delete(a.sessions, id)
		}
	}
	a.mu.Unlock()
}

// CreateSession creates a regular authenticated session with the given TTL.
func (a *AuthManager) CreateSession(ttl time.Duration) (Session, error) {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	sid, err := randomToken(32)
	if err != nil {
		return Session{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	a.pruneLocked()
	sess := Session{
		ID:        sid,
		IsSetup:   false,
		ExpiresAt: a.now().Add(ttl),
	}
	a.insertSessionLocked(sess)
	return sess, nil
}

// ValidateSession looks up and validates a session ID.
func (a *AuthManager) ValidateSession(id string) (Session, bool) {
	if strings.TrimSpace(id) == "" {
		return Session{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	sess, ok := a.sessions[id]
	if !ok {
		return Session{}, false
	}
	if !a.now().Before(sess.ExpiresAt) {
		delete(a.sessions, id)
		return Session{}, false
	}
	return sess, true
}

// RevokeSession removes a single session.
func (a *AuthManager) RevokeSession(id string) {
	a.mu.Lock()
	delete(a.sessions, id)
	a.mu.Unlock()
}

// RevokeAll clears all active sessions (used on password change).
func (a *AuthManager) RevokeAll() {
	a.mu.Lock()
	clear(a.sessions)
	a.mu.Unlock()
}

func (a *AuthManager) pruneLocked() {
	now := a.now()
	for id, s := range a.sessions {
		if !now.Before(s.ExpiresAt) {
			delete(a.sessions, id)
		}
	}
}

func (a *AuthManager) insertSessionLocked(sess Session) {
	if len(a.sessions) >= maxSessions {
		var oldestID string
		var oldestTime time.Time
		for id, s := range a.sessions {
			if oldestID == "" || s.ExpiresAt.Before(oldestTime) {
				oldestID = id
				oldestTime = s.ExpiresAt
			}
		}
		if oldestID != "" {
			delete(a.sessions, oldestID)
		}
	}
	a.sessions[sess.ID] = sess
}

func randomToken(numBytes int) (string, error) {
	if numBytes <= 0 {
		return "", errors.New("invalid token length")
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("csprng read failed: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
