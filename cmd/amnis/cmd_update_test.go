// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func setupOTATestEnv(t *testing.T, newBinContent []byte) (repoURL string, downloadHits *int) {
	t.Helper()
	tmpDir := t.TempDir()
	isolateServiceGlobals(t, tmpDir)

	origAmnis, origLink, origAWG, origClient, origVerify, origWait, origVer := targetAmnisBin, targetAmnisLink, targetAWGBin, otaHTTPClient, verifyNewBinary, waitDaemonReady, version
	targetAmnisBin = filepath.Join(tmpDir, "sbin", "amnis")
	targetAmnisLink = filepath.Join(tmpDir, "bin", "amnis")
	targetAWGBin = filepath.Join(tmpDir, "bin", "amneziawg-go")
	waitDaemonReady = func(context.Context, time.Duration) bool { return true }
	_ = os.MkdirAll(filepath.Dir(targetAmnisBin), 0o755)
	_ = os.MkdirAll(filepath.Dir(targetAmnisLink), 0o755)
	_ = os.WriteFile(targetAmnisBin, []byte("#!/bin/sh\necho amnis-old\n"), 0o755)
	_ = os.WriteFile(targetAWGBin, []byte("old-awg"), 0o755)

	archTarget, sumSuffix, err := resolveUpdateArch(runtime.GOARCH)
	if err != nil {
		t.Skipf("unsupported host arch %s", runtime.GOARCH)
	}
	tarName := "amnis_2.0.0_" + archTarget + ".tar.gz"
	tarBytes := buildTestTarGz(t, map[string][]byte{
		"amnis":        newBinContent,
		"amneziawg-go": []byte("new-awg"),
	})
	sumHex := sha256.Sum256(tarBytes)
	validChecksums := hex.EncodeToString(sumHex[:]) + "  " + tarName + "\n"

	hits := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/repos/org/amnis/releases":
			_, _ = w.Write([]byte(`[{"tag_name":"v2.0.0"}]`))
		case "/org/amnis/releases/download/v2.0.0/" + tarName:
			hits++
			_, _ = w.Write(tarBytes)
		case "/org/amnis/releases/download/v2.0.0/checksums-" + sumSuffix + ".txt":
			_, _ = w.Write([]byte(validChecksums))
		default:
			http.NotFound(w, r)
		}
	}))
	otaHTTPClient = ts.Client()

	t.Cleanup(func() {
		ts.Close()
		targetAmnisBin, targetAmnisLink, targetAWGBin = origAmnis, origLink, origAWG
		otaHTTPClient, verifyNewBinary, waitDaemonReady, version = origClient, origVerify, origWait, origVer
	})
	return ts.URL + "/org/amnis", &hits
}

func TestRunUpdate_SkipsWhenUpToDateAndHonorsForce(t *testing.T) {
	repoURL, hits := setupOTATestEnv(t, []byte("#!/bin/sh\necho amnis-new\n"))
	version = "2.0.0"

	// Without --force: must skip download when already on latest release.
	if err := runUpdate(context.Background(), []string{"--repo", repoURL}, logger.NewDiscard()); err != nil {
		t.Fatalf("runUpdate up-to-date failed: %v", err)
	}
	if *hits != 0 {
		t.Fatalf("expected 0 downloads when already on latest release, got %d", *hits)
	}

	// With --force: must download and install.
	if err := runUpdate(context.Background(), []string{"--force", "--repo", repoURL}, logger.NewDiscard()); err != nil {
		t.Fatalf("runUpdate --force failed: %v", err)
	}
	if *hits != 1 {
		t.Fatalf("expected 1 download with --force, got %d", *hits)
	}
	if _, err := os.Stat(targetAmnisBin + ".bak"); !os.IsNotExist(err) {
		t.Error("expected .bak file cleaned up after successful commit")
	}
}

func TestRunUpdate_RollsBackOnSmokeCheckOrRestartFailure(t *testing.T) {
	// 1. Broken binary fails smoke-check (`exit 1`) -> must roll back both binaries.
	repoURL, _ := setupOTATestEnv(t, []byte("#!/bin/sh\nexit 1\n"))
	version = "1.0.0"

	if err := runUpdate(context.Background(), []string{"--repo", repoURL}, logger.NewDiscard()); err == nil {
		t.Fatal("expected error when new binary fails smoke-check")
	}
	gotAmnis, _ := os.ReadFile(targetAmnisBin)
	gotAWG, _ := os.ReadFile(targetAWGBin)
	if !strings.Contains(string(gotAmnis), "amnis-old") || string(gotAWG) != "old-awg" {
		t.Fatalf("expected rollback to old binaries after smoke-check failure, got amnis=%q awg=%q", gotAmnis, gotAWG)
	}

	// 2. Service restart fails -> must roll back to old binaries.
	repoURL2, _ := setupOTATestEnv(t, []byte("#!/bin/sh\necho amnis-new\n"))
	version = "1.0.0"
	restarts := 0
	serviceRunner = func(_ string, _ ...string) *exec.Cmd {
		restarts++
		if restarts == 1 {
			return exec.Command("sh", "-c", "exit 1")
		}
		return exec.Command("sh", "-c", "true")
	}

	if err := runUpdate(context.Background(), []string{"--repo", repoURL2}, logger.NewDiscard()); err == nil {
		t.Fatal("expected error when service restart fails")
	}
	gotAmnis, _ = os.ReadFile(targetAmnisBin)
	gotAWG, _ = os.ReadFile(targetAWGBin)
	if !strings.Contains(string(gotAmnis), "amnis-old") || string(gotAWG) != "old-awg" {
		t.Fatalf("expected rollback to old binaries after restart failure, got amnis=%q awg=%q", gotAmnis, gotAWG)
	}
	if restarts != 2 {
		t.Errorf("expected 2 restart calls (failed new + rollback old), got %d", restarts)
	}
}

func TestDeriveReleaseAPIURL_AndGitHubFetch(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/AmnisProject/amnis/releases/latest" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Accept") != "application/vnd.github+json" {
			http.Error(w, "missing accept header", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"tag_name":"v1.0.0"}`))
	}))
	origBase, origClient := githubAPIBase, otaHTTPClient
	githubAPIBase = ts.URL
	otaHTTPClient = ts.Client()
	t.Cleanup(func() {
		ts.Close()
		githubAPIBase, otaHTTPClient = origBase, origClient
	})

	apiURL, isGH, err := deriveReleaseAPIURL("https://github.com/AmnisProject/amnis")
	if err != nil || !isGH || apiURL != ts.URL+"/repos/AmnisProject/amnis/releases/latest" {
		t.Fatalf("unexpected GitHub API derivation: url=%q isGH=%v err=%v", apiURL, isGH, err)
	}
	tag, err := fetchLatestReleaseTag(context.Background(), apiURL, isGH)
	if err != nil || tag != "v1.0.0" {
		t.Fatalf("fetchLatestReleaseTag(github) = %q, err=%v", tag, err)
	}

	giteaURL, isGH2, err := deriveReleaseAPIURL("https://git.example.invalid/org/amnis")
	if err != nil || isGH2 || giteaURL != "https://git.example.invalid/api/v1/repos/org/amnis/releases?limit=1" {
		t.Fatalf("unexpected Gitea API derivation: url=%q isGH=%v err=%v", giteaURL, isGH2, err)
	}
}
