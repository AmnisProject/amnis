// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package atomicfs provides crash-safe atomic file writes with fsync for Flash-backed filesystems.
package atomicfs

import (
	"fmt"
	"os"
	"path/filepath"
)

// WriteFile writes data atomically to path using the embedded-safe protocol:
// 1. Write to a unique temp file in the destination directory.
// 2. Apply exact permissions.
// 3. Fsync the file to flush data to Flash.
// 4. Close the file BEFORE renaming.
// 5. Atomically rename temp file over path.
// 6. Fsync the parent directory to commit metadata (critical for Kernel 4.9).
func WriteFile(path string, data []byte, perm os.FileMode) (err error) {
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("atomicfs: mkdir %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".amnis-*.tmp")
	if err != nil {
		return fmt.Errorf("atomicfs: create temp in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	closed := false
	defer func() {
		if !closed {
			_ = tmp.Close()
		}
		if err != nil {
			_ = os.Remove(tmpPath)
		}
	}()

	if err = tmp.Chmod(perm); err != nil {
		return fmt.Errorf("atomicfs: chmod %s: %w", tmpPath, err)
	}
	if _, err = tmp.Write(data); err != nil {
		return fmt.Errorf("atomicfs: write %s: %w", tmpPath, err)
	}
	if err = tmp.Sync(); err != nil {
		return fmt.Errorf("atomicfs: sync %s: %w", tmpPath, err)
	}
	closed = true
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("atomicfs: close %s: %w", tmpPath, err)
	}
	if err = os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("atomicfs: rename %s -> %s: %w", tmpPath, path, err)
	}

	_ = syncDir(dir)
	return nil
}

func syncDir(dir string) error {
	df, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() {
		_ = df.Close()
	}()
	return df.Sync()
}
