// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import (
	"context"
	"os/exec"
)

// ExecRunner is the contract for running external binaries from telemetry providers.
// Providers depend on this abstraction rather than os/exec directly, enabling
// hermetic unit tests without real system utilities (ipset, iptables, etc.).
//
// Implementations MUST honour the context deadline: a provider that hangs blocks
// the entire Hub.Refresh cycle on sequential MIPS execution.
type ExecRunner func(ctx context.Context, name string, args ...string) ([]byte, error)

// DefaultExec is the production ExecRunner. It spawns the given binary and
// returns its standard output, or the wrapped error on non-zero exit / timeout.
func DefaultExec(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).Output()
}
