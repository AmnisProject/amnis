// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package sysctx_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/sysctx"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
)

func TestInit_RetriesAfterTransientError(t *testing.T) {
	sysctx.Reset()
	t.Cleanup(sysctx.Reset)

	calls := 0
	mock := rcitest.NewMockClient()
	mock.GetVersionFunc = func(_ context.Context) (*rci.ShowVersionResponse, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("transient RCI error")
		}
		return &rci.ShowVersionResponse{
			Model:   "KN-1011",
			Release: "5.01.C.5",
			Arch:    "mips",
			NDW: rci.VersionFeatures{
				Features:   "hwnat, , wireguard",
				Components: "dns-https,wireguard",
			},
		}, nil
	}

	if err := sysctx.Init(context.Background(), mock, logger.NewDiscard()); err == nil {
		t.Fatal("expected first Init to fail on transient RCI error")
	}
	if sysctx.Get() != nil {
		t.Fatal("expected Get() == nil after failed Init")
	}

	if err := sysctx.Init(context.Background(), mock, logger.NewDiscard()); err != nil {
		t.Fatalf("second Init should succeed after transient failure, got: %v", err)
	}
	sc := sysctx.Get()
	if sc == nil || sc.Model != "KN-1011" {
		t.Fatalf("unexpected SystemContext: %+v", sc)
	}
	if _, hasEmpty := sc.Features[""]; hasEmpty {
		t.Error("empty feature key should not be inserted")
	}
	if !sc.HasDOH() || !sc.HasWireguard() || !sc.Capabilities.PPE {
		t.Errorf("expected DOH, Wireguard, and PPE detected: %+v", sc)
	}

	debugPath := filepath.Join(t.TempDir(), "sysctx.json")
	if err := sc.SaveDebug(debugPath); err != nil {
		t.Fatalf("SaveDebug failed: %v", err)
	}
	info, err := os.Stat(debugPath)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("SaveDebug file perm = %o, err=%v", info.Mode().Perm(), err)
	}
}
