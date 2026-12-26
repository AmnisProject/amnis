// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// CacheManager handles atomic shadow-cache persistence for ULM provider lists.
type CacheManager struct {
	cacheDir string
	logger   *slog.Logger
}

// NewCacheManager initializes a cache manager for cacheDir.
func NewCacheManager(cacheDir string, logger *slog.Logger) *CacheManager {
	if logger == nil {
		logger = slog.Default()
	}
	return &CacheManager{
		cacheDir: cacheDir,
		logger:   logger.With(slog.String("component", "ulm-cache")),
	}
}

// EnsureDir creates the cache directory if it does not exist.
func (m *CacheManager) EnsureDir() error {
	if err := os.MkdirAll(m.cacheDir, 0o755); err != nil {
		return fmt.Errorf("ulm-cache: create dir: %w", err)
	}
	return nil
}

// GetCachePath returns a sanitized cache path confined inside cacheDir.
func (m *CacheManager) GetCachePath(p *Provider) string {
	return filepath.Join(m.cacheDir, sanitizeCacheID(p.ID)+".bin")
}

func sanitizeCacheID(id string) string {
	base := filepath.Base(strings.TrimSpace(id))
	var out strings.Builder
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			out.WriteRune(r)
		}
	}
	if out.Len() == 0 {
		return "provider"
	}
	return out.String()
}

// OpenCache opens the locally cached list for a provider.
func (m *CacheManager) OpenCache(p *Provider) (io.ReadCloser, error) {
	return os.Open(m.GetCachePath(p))
}

// RemoveCache deletes the cached file for a provider if present.
func (m *CacheManager) RemoveCache(p *Provider) error {
	if p == nil || p.ID == "" {
		return nil
	}
	if err := os.Remove(m.GetCachePath(p)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// SaveWithTee wraps r to stream bytes into a temporary cache file.
// Call commit() after successful consumption to atomically rename the cache file into place.
func (m *CacheManager) SaveWithTee(_ context.Context, p *Provider, r io.ReadCloser) (reader io.ReadCloser, commit func() error) {
	if err := m.EnsureDir(); err != nil {
		m.logger.Error("failed to ensure cache directory", slog.Any("error", err))
		return r, func() error { return nil }
	}

	targetPath := m.GetCachePath(p)
	tmpFile, err := os.CreateTemp(m.cacheDir, ".ulm-*.tmp")
	if err != nil {
		m.logger.Error("failed to create temporary cache file",
			slog.String("path", targetPath),
			slog.Any("error", err))
		return r, func() error { return nil }
	}

	wrapped := &teeReadCloser{
		reader:  io.TeeReader(r, tmpFile),
		src:     r,
		tmpFile: tmpFile,
		tmpPath: tmpFile.Name(),
	}

	commit = func() error {
		if err := wrapped.closeTmp(); err != nil {
			_ = os.Remove(wrapped.tmpPath)
			return err
		}
		if err := os.Rename(wrapped.tmpPath, targetPath); err != nil {
			_ = os.Remove(wrapped.tmpPath)
			return fmt.Errorf("ulm-cache: rename: %w", err)
		}
		m.logger.Debug("provider cache updated atomically", slog.String("provider", p.ID))
		return nil
	}

	return wrapped, commit
}

type teeReadCloser struct {
	reader  io.Reader
	src     io.Closer
	tmpFile *os.File
	tmpPath string
	closed  bool
}

func (t *teeReadCloser) Read(p []byte) (int, error) {
	return t.reader.Read(p)
}

func (t *teeReadCloser) closeTmp() error {
	if t.closed || t.tmpFile == nil {
		return nil
	}
	t.closed = true
	if err := t.tmpFile.Sync(); err != nil {
		_ = t.tmpFile.Close()
		return fmt.Errorf("ulm-cache: sync: %w", err)
	}
	if err := t.tmpFile.Close(); err != nil {
		return fmt.Errorf("ulm-cache: close: %w", err)
	}
	return nil
}

// Discard closes and deletes the temporary cache file without committing it.
func (t *teeReadCloser) Discard() {
	_ = t.closeTmp()
	if t.tmpPath != "" {
		_ = os.Remove(t.tmpPath)
	}
}

func (t *teeReadCloser) Close() error {
	srcErr := t.src.Close()
	_ = t.closeTmp()
	return srcErr
}
