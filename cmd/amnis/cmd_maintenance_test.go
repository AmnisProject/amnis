// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
)

func TestMaintenanceLoop_SIGUSR1DebounceAndDriftWatchdog_BUG09(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 4)
	reasons := make(chan string, 8)
	driftErr := make(chan error, 1)
	driftErr <- nil

	done := make(chan struct{})
	go func() {
		defer close(done)
		runMaintenanceLoop(ctx, sigCh, maintenanceOptions{
			watchdogInterval: 20 * time.Millisecond,
			debounceDelay:    25 * time.Millisecond,
			ulmInterval:      time.Hour,
			reloadConfig:     func() (bool, *config.AmnisConfig) { return false, config.Default() },
			checkDrift: func(context.Context, *config.AmnisConfig) error {
				select {
				case err := <-driftErr:
					return err
				default:
					return nil
				}
			},
			onReconcile: func(_ context.Context, reason string) {
				reasons <- reason
			},
		})
	}()

	// Burst of 3 SIGUSR1 signals from NDM hook must coalesce into a single debounced reconcile.
	sigCh <- syscall.SIGUSR1
	sigCh <- syscall.SIGUSR1
	sigCh <- syscall.SIGUSR1

	select {
	case got := <-reasons:
		if got != "ndm-hook-sigusr1" {
			t.Fatalf("expected ndm-hook-sigusr1, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SIGUSR1 debounced reconcile")
	}

	// Inject silent mangle drift (without SIGUSR1): watchdog must detect and trigger reconcile.
	driftErr <- errors.New("AMNIS_MANGLE chain is empty")
	select {
	case got := <-reasons:
		if got != "mangle-drift-watchdog" {
			t.Fatalf("expected mangle-drift-watchdog, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for mangle-drift-watchdog reconcile")
	}

	cancel()
	<-done
}
