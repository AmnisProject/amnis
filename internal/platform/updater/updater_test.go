// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package updater

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestIsUpdateAvailable(t *testing.T) {
	t.Parallel()
	cases := []struct {
		cur    string
		latest string
		want   bool
	}{
		{"0.57.1", "v0.57.1", false},
		{"v0.57.1", "v0.57.2", true},
		{"v0.57.2", "v0.57.1", false},
		{"v0.57.1-rc.1", "v0.57.1", true},
		{"v0.57.1", "v0.57.1-rc.1", false},
		{"v0.9.0", "v0.10.0", true},
		{"dev", "v0.57.1", true},
		{"0.57.1", "", false},
	}
	for _, tc := range cases {
		if got := IsUpdateAvailable(tc.cur, tc.latest); got != tc.want {
			t.Errorf("IsUpdateAvailable(%q, %q) = %v, want %v", tc.cur, tc.latest, got, tc.want)
		}
	}
}

func TestServiceCheck_CachesAndHonorsForce(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/org/amnis/releases" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		_, _ = w.Write([]byte(`[{"tag_name":"v0.58.0"}]`))
	}))
	t.Cleanup(ts.Close)

	svc := NewService(&Config{
		CurrentVersion: "0.57.1",
		RepoURL:        ts.URL + "/org/amnis",
		HTTPClient:     ts.Client(),
		CacheTTL:       5 * time.Minute,
	})

	r1 := svc.Check(context.Background(), false)
	if r1.Error != "" || !r1.Available || r1.Latest != "v0.58.0" {
		t.Fatalf("unexpected first check: %+v", r1)
	}
	r2 := svc.Check(context.Background(), false)
	if !r2.Available || hits.Load() != 1 {
		t.Fatalf("expected cached check with 1 HTTP hit, got hits=%d res=%+v", hits.Load(), r2)
	}
	r3 := svc.Check(context.Background(), true)
	if !r3.Available || hits.Load() != 2 {
		t.Fatalf("expected force check to bypass cache (2 hits), got hits=%d", hits.Load())
	}
}

func TestResolveArchAndReleaseAssetNames(t *testing.T) {
	t.Parallel()

	target, sum, err := ResolveArch("arm")
	if err != nil || target != "linux_armv7" || sum != "armv7" {
		t.Fatalf("ResolveArch(arm) = (%q, %q, %v)", target, sum, err)
	}
	tarName, sumFile := ReleaseAssetNames("", "", "v1.2.0", "linux_arm64", "arm64")
	if tarName != "amnis_1.2.0_linux_arm64.tar.gz" || sumFile != "checksums-arm64.txt" {
		t.Fatalf("default asset names = (%q, %q)", tarName, sumFile)
	}
	wrtTar, wrtSum := ReleaseAssetNames("amnis-wrt", "checksums-openwrt.txt", "v1.2.0-beta.1", "linux_armv7", "armv7")
	if wrtTar != "amnis-wrt_1.2.0-beta.1_linux_armv7.tar.gz" || wrtSum != "checksums-openwrt.txt" {
		t.Fatalf("openwrt asset names = (%q, %q)", wrtTar, wrtSum)
	}
}

func TestWaitDaemonReadyWith_RequiresReadyMarkerAndPort(t *testing.T) {
	t.Parallel()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	dir := t.TempDir()
	readyFile := filepath.Join(dir, "amnis.ready")
	pidFile := filepath.Join(dir, "amnis.pid")
	envFile := filepath.Join(dir, "amnis.env")
	myPID := strconv.Itoa(os.Getpid()) + "\n"

	// Port open, but no ready marker yet (BUG-14 window): must NOT report ready.
	if isDaemonReady(ln.Addr().String(), readyFile, pidFile, envFile) {
		t.Fatal("expected not ready when readyFile is missing even though port is listening")
	}

	// Ready marker with dead/stale PID: must NOT report ready.
	if err := os.WriteFile(readyFile, []byte("99999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if isDaemonReady(ln.Addr().String(), readyFile, pidFile, envFile) {
		t.Fatal("expected not ready for stale PID")
	}

	// Ready marker matches live PID and port is open: must report ready.
	if err := os.WriteFile(pidFile, []byte(myPID), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(readyFile, []byte(myPID), 0o600); err != nil {
		t.Fatal(err)
	}
	if !waitDaemonReadyWith(context.Background(), time.Second, ln.Addr().String(), readyFile, pidFile, envFile) {
		t.Fatal("expected ready when live PID marker and TCP port are both present")
	}

	// PAUSED state with closed TCP port still becomes ready once marker is written.
	_ = ln.Close()
	if isDaemonReady(ln.Addr().String(), readyFile, pidFile, envFile) {
		t.Fatal("expected not ready when TCP port is closed in running mode")
	}
	if err := os.WriteFile(envFile, []byte("AMNIS_STATE=paused\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !isDaemonReady(ln.Addr().String(), readyFile, pidFile, envFile) {
		t.Fatal("expected ready in PAUSED mode once readyFile has live PID")
	}
}

func TestCheckOTARedirectAndAtomicReplace_A3(t *testing.T) {
	t.Parallel()

	ghOrigin, _ := url.Parse("https://github.com/AmnisProject/amnis/releases/download/v1.2.18/amnis.tar.gz")
	ghCDN, _ := url.Parse("https://objects.githubusercontent.com/github-production-release-asset/123")
	evilHost, _ := url.Parse("https://evil.example/amnis.tar.gz")
	httpDown, _ := url.Parse("http://objects.githubusercontent.com/asset")

	if err := checkOTARedirect(&http.Request{URL: ghCDN}, []*http.Request{{URL: ghOrigin}}); err != nil {
		t.Fatalf("expected GitHub CDN redirect allowed, got: %v", err)
	}
	if err := checkOTARedirect(&http.Request{URL: evilHost}, []*http.Request{{URL: ghOrigin}}); err == nil {
		t.Fatal("expected redirect from GitHub to untrusted host blocked")
	}
	if err := checkOTARedirect(&http.Request{URL: httpDown}, []*http.Request{{URL: ghOrigin}}); err == nil {
		t.Fatal("expected HTTPS->HTTP redirect blocked")
	}

	dir := t.TempDir()
	dst := filepath.Join(dir, "amnis")
	if err := os.WriteFile(dst, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	entry, err := extractAndReplace(bytes.NewReader([]byte("new-binary")), dst)
	if err != nil {
		t.Fatalf("extractAndReplace: %v", err)
	}
	if !entry.hadOldFile {
		t.Fatal("expected hadOldFile=true")
	}
	gotNew, _ := os.ReadFile(dst)
	gotBak, _ := os.ReadFile(entry.bak)
	if string(gotNew) != "new-binary" || string(gotBak) != "old-binary" {
		t.Fatalf("unexpected files after replace: dst=%q bak=%q", gotNew, gotBak)
	}
	(&Backup{entries: []backupEntry{entry}}).Rollback()
	gotRolled, _ := os.ReadFile(dst)
	if string(gotRolled) != "old-binary" {
		t.Fatalf("expected rollback to restore old-binary, got %q", gotRolled)
	}
}
