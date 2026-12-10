// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func TestLinkMonitor_Basic(t *testing.T) {
	l := logger.NewDiscard()
	lm := NewLinkMonitor(l)

	// These will mostly fail or timeout because we are not in a real kernel with these interfaces,
	// but we want to cover the code paths and logging.
	timeout := 10 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	t.Run("WaitInterface_Timeout", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping netlink timeout test in -short mode")
		}
		err := lm.WaitInterface(ctx, "amnis-nonexistent0")
		if err == nil {
			t.Error("expected timeout error for nonexistent interface")
		}
	})

	t.Run("DisableIPv6_ValidationAndMissingIface", func(t *testing.T) {
		for _, bad := range []string{"", ".", "..", "../lo", "eth0/bad", "bad name"} {
			if err := lm.DisableIPv6(bad); err == nil {
				t.Errorf("DisableIPv6(%q) expected validation error, got nil", bad)
			}
		}
		if err := lm.DisableIPv6("amnis-nonexistent0"); err == nil {
			t.Error("expected error for nonexistent interface")
		}
	})
}
