// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package meta

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestBuildIPKScript(t *testing.T) {
	t.Parallel()

	scriptPath, err := filepath.Abs("../../scripts/build-ipk.sh")
	if err != nil {
		t.Fatalf("resolve build-ipk.sh: %v", err)
	}

	tmp := t.TempDir()
	dummyBin := filepath.Join(tmp, "amnis")
	if err = os.WriteFile(dummyBin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write dummy amnis: %v", err)
	}
	dummyAWG := filepath.Join(tmp, "amneziawg-go")
	if err = os.WriteFile(dummyAWG, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write dummy amneziawg-go: %v", err)
	}

	outIPK := filepath.Join(tmp, "amnis_0.0.1_mipsel-3.4.ipk")
	cmd := exec.CommandContext(t.Context(), "sh", scriptPath,
		"--version", "0.0.1",
		"--arch", "mipsel-3.4",
		"--bin", dummyBin,
		"--awg", dummyAWG,
		"--out", outIPK,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build-ipk.sh failed: %v\n%s", err, string(out))
	}

	info, err := os.Stat(outIPK)
	if err != nil {
		t.Fatalf("stat output ipk: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("output ipk is empty")
	}
}

func TestBuildOpenWrtIPKScript(t *testing.T) {
	t.Parallel()

	scriptPath, err := filepath.Abs("../../scripts/build-openwrt-ipk.sh")
	if err != nil {
		t.Fatalf("resolve build-openwrt-ipk.sh: %v", err)
	}

	tmp := t.TempDir()
	dummyBin := filepath.Join(tmp, "amnis")
	if err = os.WriteFile(dummyBin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write dummy amnis: %v", err)
	}
	dummyAWG := filepath.Join(tmp, "amneziawg-go")
	if err = os.WriteFile(dummyAWG, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write dummy amneziawg-go: %v", err)
	}

	outIPK := filepath.Join(tmp, "amnis_0.0.1_aarch64_generic.ipk")
	cmd := exec.CommandContext(t.Context(), "sh", scriptPath,
		"--version", "0.0.1",
		"--arch", "aarch64_generic",
		"--bin", dummyBin,
		"--awg", dummyAWG,
		"--out", outIPK,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build-openwrt-ipk.sh failed: %v\n%s", err, string(out))
	}

	info, err := os.Stat(outIPK)
	if err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty openwrt ipk: err=%v", err)
	}
}
