// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Commander defines the abstraction for executing system commands.
type Commander interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type realCommander struct{}

func (c *realCommander) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "iptables" {
		args = append([]string{"-w"}, args...)
	}
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// deleteAll loops iptables -D up to a bounded count to remove duplicate rules safely.
func (m *iptablesManager) deleteAll(ctx context.Context, args ...string) {
	for range 8 {
		if err := m.run(ctx, args...); err != nil {
			return
		}
	}
}

func (m *iptablesManager) ensureRule(ctx context.Context, args []string) (bool, error) {
	var checkArgs []string
	if len(args) > 4 && args[2] == "-I" {
		checkArgs = make([]string, 0, len(args)-1)
		checkArgs = append(checkArgs, args[0], args[1], "-C", args[3])
		checkArgs = append(checkArgs, args[5:]...)
	} else {
		checkArgs = make([]string, len(args))
		copy(checkArgs, args)
		checkArgs[2] = "-C"
	}

	if err := m.run(ctx, checkArgs...); err == nil {
		return false, nil
	}
	return true, m.run(ctx, args...)
}

func (m *iptablesManager) run(ctx context.Context, args ...string) error {
	const name = "iptables"
	out, err := m.exec.Run(ctx, name, args...)
	if err != nil {
		if strings.Contains(string(out), "Chain already exists") {
			return nil
		}
		return fmt.Errorf("command %s %v failed: %s (%w)", name, args, string(out), err)
	}
	return nil
}
