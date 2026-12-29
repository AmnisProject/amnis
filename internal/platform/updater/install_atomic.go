// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package updater

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func extractAndReplace(r io.Reader, dst string) (backupEntry, error) {
	dir := filepath.Dir(dst)
	out, err := os.CreateTemp(dir, "."+filepath.Base(dst)+".ota.*")
	if err != nil {
		return backupEntry{}, err
	}
	tmpDst := out.Name()
	cleanupTmp := func() { _ = os.Remove(tmpDst) }

	n, err := io.Copy(out, io.LimitReader(r, MaxBinaryBytes+1))
	if err != nil || n > MaxBinaryBytes {
		_ = out.Close()
		cleanupTmp()
		if n > MaxBinaryBytes {
			return backupEntry{}, errors.New("update: extracted binary exceeds 32 MB limit")
		}
		return backupEntry{}, err
	}
	//nolint:gosec // G302: extracted router binary requires executable 0755 permissions
	if err := out.Chmod(0o755); err != nil {
		_ = out.Close()
		cleanupTmp()
		return backupEntry{}, err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		cleanupTmp()
		return backupEntry{}, err
	}
	if err := out.Close(); err != nil {
		cleanupTmp()
		return backupEntry{}, err
	}

	bakDst := dst + ".bak"
	hadExisting := false
	if _, statErr := os.Stat(dst); statErr == nil {
		if err := createBackupInPlace(dst, bakDst); err != nil {
			cleanupTmp()
			return backupEntry{}, fmt.Errorf("update: backup %s failed: %w", dst, err)
		}
		hadExisting = true
	}
	// Single atomic rename ensures dst never disappears from Flash on sudden power loss.
	if err := os.Rename(tmpDst, dst); err != nil {
		cleanupTmp()
		if hadExisting {
			_ = os.Remove(bakDst)
		}
		return backupEntry{}, err
	}
	syncDir(dir)
	return backupEntry{dst: dst, bak: bakDst, hadOldFile: hadExisting}, nil
}

func createBackupInPlace(src, dst string) error {
	_ = os.Remove(dst)
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	//nolint:gosec // G302: router binary backup preserves executable 0755 permissions
	_ = tmp.Chmod(0o755)
	_ = tmp.Sync()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
