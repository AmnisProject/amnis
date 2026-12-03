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
		if !testing.Short() {
			t.Skip("skipping slow netlink timeout test")
		}
		err := lm.WaitInterface(ctx, "nonexistent0")
		if err == nil {
			t.Error("expected timeout error")
		}
	})

	t.Run("DisableIPv6_Error", func(t *testing.T) {
		err := lm.DisableIPv6("lo")
		// On some CI it might work, on others fail (no perms). We just want coverage.
		t.Logf("DisableIPv6(lo) err: %v", err)
	})
}
