// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package updater

import (
	"context"
	"net/http"
	"net/http/httptest"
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
