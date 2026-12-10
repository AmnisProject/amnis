// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/api"
)

func TestDetectSystemInfoAndReleaseParser(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	modelFile := filepath.Join(tmp, "model")
	releaseFile := filepath.Join(tmp, "openwrt_release")
	kmodDir := filepath.Join(tmp, "amneziawg")
	awgBin := filepath.Join(tmp, "amneziawg-go")

	if err := os.WriteFile(modelFile, []byte("GL.iNet GL-MT3000\n\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(releaseFile, []byte(
		"DISTRIB_ID='OpenWrt'\n"+
			"DISTRIB_RELEASE='24.10.0'\n"+
			"DISTRIB_TARGET='mediatek/filogic'\n"+
			"DISTRIB_DESCRIPTION='OpenWrt 24.10.0 r28427'\n",
	), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(kmodDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(awgBin, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	info := detectSystemInfoFrom(modelFile, releaseFile, kmodDir, awgBin)
	if info.Model != "GL.iNet GL-MT3000" {
		t.Errorf("Model = %q, want GL.iNet GL-MT3000", info.Model)
	}
	if info.OSRelease != "OpenWrt 24.10.0 r28427" {
		t.Errorf("OSRelease = %q, want OpenWrt 24.10.0 r28427", info.OSRelease)
	}
	if info.Target != "mediatek/filogic" {
		t.Errorf("Target = %q, want mediatek/filogic", info.Target)
	}
	if !info.HasAWGGo || !info.HasKmodAWG {
		t.Errorf("expected HasAWGGo=true and HasKmodAWG=true, got %+v", info)
	}
	if len(info.Segments) == 0 || info.SelectedBridge == "" {
		t.Errorf("expected default LAN segment fallback, got %+v", info)
	}
}

func TestAPIController_SplitWiFiUnsupportedAndIdentity(t *testing.T) {
	t.Parallel()
	id := Identity{}
	if id.PlatformName() != "openwrt" || id.Paths().ConfigDir != "/etc/amnis" {
		t.Fatalf("unexpected Identity: %s %+v", id.PlatformName(), id.Paths())
	}

	ctrl := NewAPIController(nil, "")
	if _, err := ctrl.ProvisionSplitWiFi(context.Background(), api.SplitWiFiSpec{SSID: "test"}); err == nil {
		t.Fatal("expected ProvisionSplitWiFi to return unsupported error on OpenWrt")
	}
	if segs := ctrl.ListLANSegments(context.Background()); len(segs) == 0 {
		t.Fatal("expected at least default br-lan segment")
	}
}
