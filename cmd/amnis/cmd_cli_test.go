// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/network"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/sysctx"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
)

func buildTestTarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, content := range files {
		hdr := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header: %v", err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatalf("tar write: %v", err)
		}
	}
	_ = tw.Close()
	_ = gw.Close()
	return buf.Bytes()
}

func TestRunUpdate_FailClosedAndSuccess(t *testing.T) {
	tmp := t.TempDir()
	isolateServiceGlobals(t, tmp)

	origAmnis, origLink, origAWG, origClient, origWait := targetAmnisBin, targetAmnisLink, targetAWGBin, otaHTTPClient, waitDaemonReady
	targetAmnisBin = filepath.Join(tmp, "sbin", "amnis")
	targetAmnisLink = filepath.Join(tmp, "bin", "amnis")
	targetAWGBin = filepath.Join(tmp, "bin", "amneziawg-go")
	waitDaemonReady = func(context.Context, time.Duration) bool { return true }
	_ = os.MkdirAll(filepath.Dir(targetAmnisLink), 0o755)
	t.Cleanup(func() {
		targetAmnisBin, targetAmnisLink, targetAWGBin, otaHTTPClient, waitDaemonReady = origAmnis, origLink, origAWG, origClient, origWait
	})

	archTarget, sumSuffix, err := resolveUpdateArch(runtime.GOARCH)
	if err != nil {
		t.Skipf("unsupported host arch %s", runtime.GOARCH)
	}
	tarName := "amnis_1.0.0_" + archTarget + ".tar.gz"
	tarBytes := buildTestTarGz(t, map[string][]byte{
		"amnis":        []byte("#!/bin/sh\necho amnis-new\n"),
		"amneziawg-go": []byte("header_protection_key_stub"),
	})
	sumHex := sha256.Sum256(tarBytes)
	validChecksums := hex.EncodeToString(sumHex[:]) + "  " + tarName + "\n"

	serveChecksums := true
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/org/amnis/releases/download/v1.0.0/" + tarName:
			_, _ = w.Write(tarBytes)
		case "/org/amnis/releases/download/v1.0.0/checksums-" + sumSuffix + ".txt":
			if !serveChecksums {
				http.Error(w, "missing", http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(validChecksums))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	otaHTTPClient = ts.Client()

	// 1. Fail-closed when checksums file is unavailable.
	serveChecksums = false
	if err := runUpdate(context.Background(), []string{"--version", "v1.0.0", "--repo", ts.URL + "/org/amnis"}, logger.NewDiscard()); err == nil {
		t.Fatal("expected fail-closed error when checksums file is 404")
	}

	// 2. Success path installs amnis + symlink + bundled amneziawg-go.
	serveChecksums = true
	serviceRunner = func(_ string, _ ...string) *exec.Cmd { return exec.Command("sh", "-c", "true") }
	if err := runUpdate(context.Background(), []string{"--version", "v1.0.0", "--repo", ts.URL + "/org/amnis"}, logger.NewDiscard()); err != nil {
		t.Fatalf("runUpdate success path failed: %v", err)
	}
	if _, statErr := os.Stat(targetAmnisBin); statErr != nil {
		t.Errorf("expected %s installed: %v", targetAmnisBin, statErr)
	}
	if _, statErr := os.Stat(targetAWGBin); statErr != nil {
		t.Errorf("expected %s installed: %v", targetAWGBin, statErr)
	}
}

func TestCmdDNS_AddListDel(t *testing.T) {
	tmp := t.TempDir()
	mgr := config.NewManager(logger.NewDiscard()).WithPath(filepath.Join(tmp, "amnis.json"))
	cfg, _ := mgr.Load("")

	if err := runDNS([]string{"add", "https://dns.example.com/dns-query", "--name", "ExampleDoH"}, cfg, mgr); err != nil {
		t.Fatalf("dns add failed: %v", err)
	}
	if err := runDNS([]string{"add", "http://insecure.example.com"}, cfg, mgr); err == nil {
		t.Fatal("expected non-https DoH URL to be rejected")
	}
	if err := runDNS([]string{"list"}, mgr.Get(), mgr); err != nil {
		t.Fatalf("dns list failed: %v", err)
	}
	if err := runDNS([]string{"del", "ExampleDoH"}, mgr.Get(), mgr); err != nil {
		t.Fatalf("dns del failed: %v", err)
	}
}

func TestCmdVPN_ParseAndLifecycle(t *testing.T) {
	tmp := t.TempDir()
	isolateServiceGlobals(t, tmp)

	id, src, err := parseVPNAddArgs([]string{"/tmp/my.conf", "--id", "nl1"})
	if err != nil || id != "nl1" || src != "/tmp/my.conf" {
		t.Fatalf("unexpected parseVPNAddArgs: id=%q src=%q err=%v", id, src, err)
	}

	l := logger.NewDiscard()
	mgr := config.NewManager(l).WithPath(filepath.Join(tmp, "amnis.json"))
	cfg, _ := mgr.Load("")
	store := vpn.NewStore(filepath.Join(tmp, "vpn"), network.NewAstGuard(l, network.NewDefaultPolicy()), l)

	validINI := "[Interface]\nPrivateKey = dGVzdC1wcml2YXRlLWtleS1hd2czMS0wMDAwMDAwMDA=\nAddress = 10.8.1.2/32\nHeaderProtectionKey = dGVzdC1ocGsta2V5LWF3ZzMxLW1vZGVhLTAwMDAwMDA=\n[Peer]\nPublicKey = dGVzdC1wdWJsaWMta2V5LWF3ZzMxLTAwMDAwMDAwMDA=\nEndpoint = 198.51.100.10:51820\nAllowedIPs = 0.0.0.0/0\n"
	confPath := filepath.Join(tmp, "test.conf")
	_ = os.WriteFile(confPath, []byte(validINI), 0o600)

	if err := runVPN(context.Background(), []string{"set", confPath}, cfg, mgr, store, nil); err != nil {
		t.Fatalf("vpn set failed: %v", err)
	}
	if len(mgr.Get().Connections) != 1 {
		t.Fatalf("expected 1 active connection, got %+v", mgr.Get().Connections)
	}
	if err := runVPN(context.Background(), []string{"del", mgr.Get().Connections[0].Profile}, mgr.Get(), mgr, store, nil); err != nil {
		t.Fatalf("vpn del failed: %v", err)
	}
	if len(mgr.Get().Connections) != 0 {
		t.Fatalf("expected 0 connections after del, got %+v", mgr.Get().Connections)
	}
}

func TestCmdCollect_CreatesValidTarGz(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "diag.tar.gz")
	if err := runCollect(context.Background(), logger.NewDiscard(), "-o", outPath); err != nil {
		t.Fatalf("runCollect failed: %v", err)
	}
	f, err := os.Open(outPath)
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("invalid gzip archive: %v", err)
	}
	_ = gz.Close()
}

func TestApp_EnsureSysCtxWithWait_RetriesUntilRCIReady(t *testing.T) {
	sysctx.Reset()
	t.Cleanup(sysctx.Reset)

	attempts := 0
	mockRCI := &rcitest.MockClient{
		GetVersionFunc: func(_ context.Context) (*rci.ShowVersionResponse, error) {
			attempts++
			if attempts < 3 {
				return nil, errors.New("connection refused")
			}
			return &rci.ShowVersionResponse{Model: "Giga (KN-1011)", Release: "5.01.C.10.0-0", Arch: "mips"}, nil
		},
	}

	app := newApp(logger.NewDiscard(), "")
	if err := app.ensureSysCtxWithWait(context.Background(), mockRCI, time.Second, time.Millisecond); err != nil {
		t.Fatalf("ensureSysCtxWithWait failed: %v", err)
	}
	if attempts != 3 {
		t.Errorf("expected 3 attempts before RCI ready, got %d", attempts)
	}
	if sc := sysctx.Get(); sc == nil || sc.OSVersion != "5.01.C.10.0-0" {
		t.Errorf("unexpected sysctx after wait: %+v", sc)
	}
}

func TestCmdUninstall_HelpAndNonInteractiveSafety(t *testing.T) {
	tmp := t.TempDir()
	isolateServiceGlobals(t, tmp)
	binPath := filepath.Join(tmp, "amnis")
	_ = os.WriteFile(binPath, []byte("keep"), 0o755)
	mgr := config.NewManager(logger.NewDiscard()).WithPath(filepath.Join(tmp, "amnis.json"))

	// --help must return nil and NEVER delete binaries.
	if err := runUninstall(context.Background(), []string{"--help"}, mgr, logger.NewDiscard()); err != nil {
		t.Fatalf("uninstall --help returned error: %v", err)
	}
	if _, err := os.Stat(binPath); err != nil {
		t.Fatalf("uninstall --help deleted binary: %v", err)
	}
	// Unknown flag must fail safely without deleting binaries.
	if err := runUninstall(context.Background(), []string{"--bogus"}, mgr, logger.NewDiscard()); err == nil {
		t.Fatal("expected error for unknown uninstall flag")
	}
	if _, err := os.Stat(binPath); err != nil {
		t.Fatalf("uninstall --bogus deleted binary: %v", err)
	}
	// Non-interactive without --yes must refuse.
	if err := runUninstall(context.Background(), nil, mgr, logger.NewDiscard()); err == nil {
		t.Fatal("expected non-interactive uninstall without --yes to fail")
	}
	if _, err := os.Stat(binPath); err != nil {
		t.Fatalf("unconfirmed uninstall deleted binary: %v", err)
	}
	// Explicit --yes proceeds.
	if err := runUninstall(context.Background(), []string{"--yes"}, mgr, logger.NewDiscard()); err != nil {
		t.Fatalf("uninstall --yes failed: %v", err)
	}
	if _, err := os.Stat(binPath); !os.IsNotExist(err) {
		t.Fatalf("expected binary removed after uninstall --yes")
	}
}
