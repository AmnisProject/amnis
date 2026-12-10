// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package vpn orchestrates the lifecycle of AmneziaWG 3.1+ VPN interfaces.
package vpn

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

// DataFetcher defines the interface for secure data retrieval.
type DataFetcher interface {
	FetchConfig(ctx context.Context, source string) ([]byte, error)
}

// ProfileMeta represents high-level metadata about a stored VPN profile.
type ProfileMeta struct {
	Name     string           `json:"name"`
	Protocol parsers.Protocol `json:"protocol"`
	Endpoint string           `json:"endpoint"`
	Path     string           `json:"path"`
}

// Store manages the persistence of AmneziaWG 3.1+ profile files with 0600 permissions.
type Store struct {
	mu    sync.RWMutex
	log   *logger.Logger
	guard DataFetcher
	dir   string
}

// NewStore creates a new profile manager for the specified directory.
func NewStore(dir string, guard DataFetcher, l *logger.Logger) *Store {
	return &Store{
		log:   l.WithComponent("vpn-store"),
		guard: guard,
		dir:   dir,
	}
}

// AddFromSource retrieves a profile from a universal source (URL, file, inline), validates and saves it.
func (s *Store) AddFromSource(ctx context.Context, name, source string) (string, error) {
	s.log.Info("importing vpn profile from source",
		slog.String(logger.KeyOp, logger.OpStoreAdd),
		slog.String(logger.KeyName, name))

	data, err := s.guard.FetchConfig(ctx, source)
	if err != nil {
		return "", fmt.Errorf("store: fetch failed: %w", err)
	}
	return s.Add(name, data)
}

// Add validates an AmneziaWG 3.1+ profile and atomically saves it with 0600 permissions.
func (s *Store) Add(name string, data []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	safeName := s.sanitizeName(name)
	if safeName == "" {
		return "", errors.New("store: profile name contains no valid characters")
	}

	if _, err := parsers.Parse(string(data), s.log.Logger); err != nil {
		return "", fmt.Errorf("store: invalid profile content: %w", err)
	}

	filename := safeName + ".conf"
	targetPath := filepath.Join(s.dir, filename)

	if err := atomicfs.WriteFile(targetPath, data, 0o600); err != nil {
		return "", fmt.Errorf("store: save failed: %w", err)
	}

	s.log.Info("vpn profile stored successfully",
		slog.String(logger.KeyOp, logger.OpStoreAdd),
		slog.String(logger.KeyPath, filename))

	return filename, nil
}

// List scans the store directory and returns metadata for all valid profiles.
func (s *Store) List() ([]ProfileMeta, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	files, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []ProfileMeta{}, nil
		}
		return nil, fmt.Errorf("store: failed to read directory: %w", err)
	}

	results := make([]ProfileMeta, 0, len(files))
	for _, f := range files {
		if f.IsDir() {
			continue
		}

		path := filepath.Join(s.dir, f.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}

		cfg, err := parsers.Parse(string(data), s.log.Logger)
		if err != nil {
			continue
		}

		results = append(results, ProfileMeta{
			Name:     f.Name(),
			Protocol: cfg.Protocol,
			Endpoint: cfg.Endpoint,
			Path:     path,
		})
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Name < results[j].Name
	})

	return results, nil
}

// Get retrieves the raw content of a profile by filename.
func (s *Store) Get(filename string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	path := filepath.Join(s.dir, filepath.Base(filename))
	return os.ReadFile(path)
}

// Delete removes a profile file from the store.
func (s *Store) Delete(filename string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := filepath.Join(s.dir, filepath.Base(filename))
	return os.Remove(path)
}

func (s *Store) sanitizeName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.TrimSuffix(name, ".conf")
	name = strings.TrimSuffix(name, ".json")
	name = strings.TrimSuffix(name, ".vpn")

	var out strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			out.WriteRune(r)
		} else if r == ' ' || r == '.' {
			out.WriteRune('-')
		}
	}
	return strings.Trim(out.String(), "-_")
}
