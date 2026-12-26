// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package updater implements fail-closed SHA-256 OTA release checks, atomic binary
// replacement, smoke-checking, and rollback for both CLI and Control API callers.
package updater

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// MaxDownloadBytes caps downloaded release archives at 32 MiB.
	MaxDownloadBytes = 32 * 1024 * 1024
	// MaxBinaryBytes caps extracted binaries at 32 MiB.
	MaxBinaryBytes = 32 * 1024 * 1024
)

type backupEntry struct {
	dst        string
	bak        string
	hadOldFile bool
}

// Backup tracks replaced binaries so failed verification or service restarts
// can roll back atomically to the previously working files.
type Backup struct {
	entries []backupEntry
}

// Commit removes saved .bak files after the updated daemon is verified healthy.
func (b *Backup) Commit() {
	if b == nil {
		return
	}
	for _, e := range b.entries {
		if e.hadOldFile {
			_ = os.Remove(e.bak)
		}
	}
}

// Rollback restores previously working binaries in reverse order.
func (b *Backup) Rollback() {
	if b == nil {
		return
	}
	for _, e := range slices.Backward(b.entries) {
		if e.hadOldFile {
			_ = os.Rename(e.bak, e.dst)
		} else {
			_ = os.Remove(e.dst)
		}
	}
}

// VerifyFileSHA256 verifies filePath against the matching entry in a GoReleaser checksums file.
func VerifyFileSHA256(filePath, fileName, sumPath string) error {
	sumData, err := os.ReadFile(sumPath)
	if err != nil {
		return err
	}
	var expected string
	for line := range strings.SplitSeq(string(sumData), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == fileName {
			expected = strings.ToLower(fields[0])
			break
		}
	}
	if expected == "" {
		return fmt.Errorf("update: %s not found in checksums file", fileName)
	}
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if actual != expected {
		return fmt.Errorf("update: SHA-256 mismatch: got %s, want %s", actual, expected)
	}
	return nil
}

// ExtractAndInstallTarball atomically installs amnis (and optional amneziawg-go) from a tar.gz archive.
func ExtractAndInstallTarball(tarPath, amnisBin, amnisLink, awgBin string) (backup *Backup, installedAWG bool, err error) {
	f, err := os.Open(tarPath)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = gz.Close() }()

	const maxArchiveBytes = 64 * 1024 * 1024
	tr := tar.NewReader(io.LimitReader(gz, maxArchiveBytes))
	backup = &Backup{}
	installedAmnis := false
	for {
		hdr, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			backup.Rollback()
			return nil, false, nextErr
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		switch filepath.Base(hdr.Name) {
		case "amnis", "amnis-core", "amnis-wrt":
			if installedAmnis {
				backup.Rollback()
				return nil, false, errors.New("update: archive contains duplicate amnis binary")
			}
			if mkErr := os.MkdirAll(filepath.Dir(amnisBin), 0o755); mkErr != nil {
				backup.Rollback()
				return nil, false, mkErr
			}
			entry, repErr := extractAndReplace(tr, amnisBin)
			if repErr != nil {
				backup.Rollback()
				return nil, false, repErr
			}
			backup.entries = append(backup.entries, entry)
			if amnisLink != "" {
				tmpLink := amnisLink + ".ota.tmp"
				_ = os.Remove(tmpLink)
				if symErr := os.Symlink(amnisBin, tmpLink); symErr != nil {
					backup.Rollback()
					return nil, false, fmt.Errorf("update: symlink %s failed: %w", amnisLink, symErr)
				}
				if renErr := os.Rename(tmpLink, amnisLink); renErr != nil {
					_ = os.Remove(tmpLink)
					backup.Rollback()
					return nil, false, fmt.Errorf("update: replace symlink %s failed: %w", amnisLink, renErr)
				}
			}
			installedAmnis = true
		case "amneziawg-go":
			if awgBin == "" || installedAWG {
				continue
			}
			if mkErr := os.MkdirAll(filepath.Dir(awgBin), 0o755); mkErr != nil {
				backup.Rollback()
				return nil, false, mkErr
			}
			entry, repErr := extractAndReplace(tr, awgBin)
			if repErr != nil {
				backup.Rollback()
				return nil, false, fmt.Errorf("update: install amneziawg-go failed: %w", repErr)
			}
			backup.entries = append(backup.entries, entry)
			installedAWG = true
		}
	}
	if !installedAmnis {
		backup.Rollback()
		return nil, false, errors.New("update: release archive did not contain an amnis binary")
	}
	return backup, installedAWG, nil
}

func extractAndReplace(r io.Reader, dst string) (backupEntry, error) {
	tmpDst := dst + ".ota.tmp"
	//nolint:gosec // G302: extracted router binary requires executable 0755 permissions
	out, err := os.OpenFile(tmpDst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return backupEntry{}, err
	}
	n, err := io.Copy(out, io.LimitReader(r, MaxBinaryBytes+1))
	if err != nil || n > MaxBinaryBytes {
		_ = out.Close()
		_ = os.Remove(tmpDst)
		if n > MaxBinaryBytes {
			return backupEntry{}, errors.New("update: extracted binary exceeds 32 MB limit")
		}
		return backupEntry{}, err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpDst)
		return backupEntry{}, err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpDst)
		return backupEntry{}, err
	}
	bakDst := dst + ".bak"
	hadExisting := false
	if _, statErr := os.Stat(dst); statErr == nil {
		if err := os.Rename(dst, bakDst); err != nil {
			_ = os.Remove(tmpDst)
			return backupEntry{}, fmt.Errorf("update: backup %s failed: %w", dst, err)
		}
		hadExisting = true
	}
	if err := os.Rename(tmpDst, dst); err != nil {
		_ = os.Remove(tmpDst)
		if hadExisting {
			_ = os.Rename(bakDst, dst)
		}
		return backupEntry{}, err
	}
	return backupEntry{dst: dst, bak: bakDst, hadOldFile: hadExisting}, nil
}
