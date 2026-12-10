// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"os"
	"os/exec"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func TestRunStartCommand_StartsBackgroundServiceByDefault(t *testing.T) {
	tmp := t.TempDir()
	isolateServiceGlobals(t, tmp)
	if err := os.WriteFile(serviceScriptPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write init script: %v", err)
	}
	t.Setenv("AMNIS_MANAGED_PID", "")

	var gotAction string
	serviceRunner = func(_ string, args ...string) *exec.Cmd {
		if len(args) > 0 {
			gotAction = args[0]
		}
		return exec.Command("sh", "-c", "true")
	}

	if isDaemonCommand([]string{"start"}) {
		t.Fatal("expected plain 'amnis start' to run via background service, not foreground daemon")
	}
	if !isDaemonCommand([]string{"start", "--foreground"}) {
		t.Fatal("expected 'amnis start --foreground' to run as foreground daemon")
	}

	app := newApp(logger.NewDiscard(), "")
	if err := runStartCommand(context.Background(), nil, app); err != nil {
		t.Fatalf("runStartCommand failed: %v", err)
	}
	if gotAction != "start" {
		t.Fatalf("expected service start invocation, got %q", gotAction)
	}
}
