// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// Manager orchestrates the Atomic Config Engine (ACE) with thread-safe deep-copy snapshots.
type Manager struct {
	mu         sync.RWMutex
	log        *logger.Logger
	cfg        *AmnisConfig
	configPath string
	lastMod    time.Time
	lastSize   int64
}

// NewManager initializes the configuration orchestration layer.
func NewManager(l *logger.Logger) *Manager {
	return &Manager{
		log:        l.WithComponent("config-ace"),
		configPath: platform.DefaultPaths().ConfigFile,
	}
}

// WithPath sets a custom configuration path (useful for testing).
func (m *Manager) WithPath(path string) *Manager {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.configPath = path
	return m
}

// Get returns a deep-copied snapshot of the current configuration safe for concurrent use.
func (m *Manager) Get() *AmnisConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.Clone()
}

// Load reads the configuration from disk, falling back to .bak or safe defaults.
func (m *Manager) Load(path string) (*AmnisConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	targetPath := path
	if targetPath == "" {
		targetPath = m.configPath
	} else {
		m.configPath = targetPath
	}

	m.log.Debug("loading system configuration", slog.String(logger.KeyPath, targetPath))

	cfg, primaryErr := m.loadFromFile(targetPath)
	if primaryErr == nil {
		m.cfg = cfg
		if info, sErr := os.Stat(targetPath); sErr == nil {
			m.lastMod = info.ModTime()
			m.lastSize = info.Size()
		}
		return cfg.Clone(), nil
	}

	m.log.Warn("primary configuration failed, attempting recovery from backup",
		slog.String(logger.KeyPath, targetPath),
		slog.Any(logger.KeyError, primaryErr))

	backupPath := targetPath + ".bak"
	cfg, bakErr := m.loadFromFile(backupPath)
	if bakErr == nil {
		m.log.Info("emergency recovery successful: restored from backup", slog.String(logger.KeyPath, backupPath))
		m.cfg = cfg
		return cfg.Clone(), nil
	}

	// Only initialize fresh defaults when neither primary nor backup exists on disk.
	// Any I/O, permission, or JSON corruption error fails closed to prevent wiping PasswordHash/configs.
	if errors.Is(primaryErr, os.ErrNotExist) && errors.Is(bakErr, os.ErrNotExist) {
		m.log.Warn("no configuration file present, applying safe defaults")
		m.cfg = Default()
		return m.cfg.Clone(), nil
	}

	return nil, fmt.Errorf("config: failed to load %s (backup recovery also failed: %w): %w", targetPath, bakErr, primaryErr)
}

// Update performs a transactional Copy-on-Write mutation with deep cloning and atomic persistence.
func (m *Manager) Update(fn func(*AmnisConfig) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.cfg == nil {
		return errors.New("config: cannot update uninitialized manager")
	}

	newCfg := m.cfg.Clone()
	if err := fn(newCfg); err != nil {
		return fmt.Errorf("config: update mutation failed: %w", err)
	}
	if err := newCfg.Validate(); err != nil {
		return fmt.Errorf("config: validation rejected changes: %w", err)
	}

	start := time.Now()
	if err := saveConfigAtomic(m.configPath, newCfg); err != nil {
		return fmt.Errorf("config: atomic commit failed: %w", err)
	}

	m.cfg = newCfg
	if info, sErr := os.Stat(m.configPath); sErr == nil {
		m.lastMod = info.ModTime()
		m.lastSize = info.Size()
	}
	_ = saveConfigAtomic(m.configPath+".bak", newCfg)

	m.log.Info("configuration transaction committed",
		slog.Duration(logger.KeyTook, time.Since(start)))

	return nil
}

// ReloadIfModified re-reads the on-disk config when an external CLI process updated it.
func (m *Manager) ReloadIfModified() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.configPath == "" {
		return false
	}
	info, err := os.Stat(m.configPath)
	if err != nil {
		return false
	}
	if !info.ModTime().After(m.lastMod) && info.Size() == m.lastSize {
		return false
	}
	cfg, err := m.loadFromFile(m.configPath)
	if err != nil {
		return false
	}
	m.cfg = cfg
	m.lastMod = info.ModTime()
	m.lastSize = info.Size()
	return true
}

func (m *Manager) loadFromFile(path string) (*AmnisConfig, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = f.Close()
	}()

	if info, statErr := f.Stat(); statErr == nil && info.Size() > MaxConfigSize {
		return nil, ErrConfigTooLarge
	}

	data, err := io.ReadAll(io.LimitReader(f, MaxConfigSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxConfigSize {
		return nil, ErrConfigTooLarge
	}

	cfg := Default()
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("json: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validation: %w", err)
	}

	return cfg, nil
}

func saveConfigAtomic(path string, cfg *AmnisConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("config: marshal failed: %w", err)
	}
	return atomicfs.WriteFile(path, data, 0o600)
}
