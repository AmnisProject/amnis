// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package updater

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func buildTestTarGz(t *testing.T, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "release.tar.gz")
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create tar.gz: %v", err)
	}
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	for name, body := range files {
		hdr := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write header %s: %v", name, err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatalf("write body %s: %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}
	return p
}

func TestVerifyFileSHA256_FailClosed(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	tarPath := filepath.Join(tmp, "amnis_1.2.2_linux_arm64.tar.gz")
	content := []byte("amnis-release-payload")
	if err := os.WriteFile(tarPath, content, 0o600); err != nil {
		t.Fatalf("write tar: %v", err)
	}
	sum := sha256.Sum256(content)
	goodHex := hex.EncodeToString(sum[:])

	sumPath := filepath.Join(tmp, "checksums-arm64.txt")
	if err := os.WriteFile(sumPath, []byte(goodHex+"  amnis_1.2.2_linux_arm64.tar.gz\n"), 0o600); err != nil {
		t.Fatalf("write checksums: %v", err)
	}
	if err := VerifyFileSHA256(tarPath, "amnis_1.2.2_linux_arm64.tar.gz", sumPath); err != nil {
		t.Fatalf("expected valid SHA-256 to pass, got: %v", err)
	}
	if err := VerifyFileSHA256(tarPath, "other.tar.gz", sumPath); err == nil {
		t.Fatal("expected error when asset is missing from checksums file")
	}
	if err := os.WriteFile(sumPath, []byte("0000000000000000000000000000000000000000000000000000000000000000  amnis_1.2.2_linux_arm64.tar.gz\n"), 0o600); err != nil {
		t.Fatalf("write bad checksums: %v", err)
	}
	if err := VerifyFileSHA256(tarPath, "amnis_1.2.2_linux_arm64.tar.gz", sumPath); err == nil {
		t.Fatal("expected error on SHA-256 mismatch")
	}
}

func TestExtractAndInstallTarball_InstallRollbackAndDuplicateReject(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	amnisBin := filepath.Join(dir, "sbin", "amnis")
	amnisLink := filepath.Join(dir, "bin", "amnis")
	awgBin := filepath.Join(dir, "bin", "amneziawg-go")
	_ = os.MkdirAll(filepath.Dir(amnisBin), 0o755)
	_ = os.MkdirAll(filepath.Dir(amnisLink), 0o755)
	_ = os.WriteFile(amnisBin, []byte("OLD_BINARY"), 0o755)

	tarPath := buildTestTarGz(t, map[string]string{
		"amnis":        "NEW_BINARY",
		"amneziawg-go": "NEW_AWG",
		"LICENSE":      "AGPL-3.0-only",
	})

	backup, hasAWG, err := ExtractAndInstallTarball(tarPath, amnisBin, amnisLink, awgBin)
	if err != nil {
		t.Fatalf("ExtractAndInstallTarball failed: %v", err)
	}
	if !hasAWG {
		t.Fatal("expected installedAWG=true")
	}
	if got, _ := os.ReadFile(amnisBin); string(got) != "NEW_BINARY" {
		t.Fatalf("expected NEW_BINARY, got %q", string(got))
	}

	// Rollback must restore OLD_BINARY and clean up new awg binary.
	backup.Rollback()
	if got, _ := os.ReadFile(amnisBin); string(got) != "OLD_BINARY" {
		t.Fatalf("expected rollback to restore OLD_BINARY, got %q", string(got))
	}
	if _, err := os.Stat(awgBin); !os.IsNotExist(err) {
		t.Fatalf("expected rollback to remove newly created awgBin, err=%v", err)
	}

	// Duplicate binary entries in a single archive must be rejected.
	dupTar := buildTestTarGz(t, map[string]string{
		"a/amnis":      "ONE",
		"b/amnis-core": "TWO",
	})
	if _, _, err := ExtractAndInstallTarball(dupTar, amnisBin, "", ""); err == nil {
		t.Fatal("expected error for archive containing duplicate amnis binaries")
	}
}

func TestValidateReleaseVersionAndSemverComparison(t *testing.T) {
	t.Parallel()

	for _, bad := range []string{"", "v1/../../evil", "v1.2.3?x=1", "v1.2", "latest", "v1.2.3/foo"} {
		if err := ValidateReleaseVersion(bad); err == nil {
			t.Errorf("ValidateReleaseVersion(%q) expected error, got nil", bad)
		}
	}
	for _, good := range []string{"v1.2.1", "1.2.2", "v1.3.0-beta.10"} {
		if err := ValidateReleaseVersion(good); err != nil {
			t.Errorf("ValidateReleaseVersion(%q) unexpected error: %v", good, err)
		}
	}
	if !IsUpdateAvailable("v1.2.0-rc.2", "v1.2.0-rc.10") {
		t.Error("expected v1.2.0-rc.10 > v1.2.0-rc.2")
	}
	if IsUpdateAvailable("v1.2.0+build-1", "v1.2.0") {
		t.Error("build metadata +build-1 must not be treated as prerelease")
	}
}
