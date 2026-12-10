// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"fmt"
	"path/filepath"
)

const collectStageName = "collect"

type collectStage struct{}

func (collectStage) Name() string { return collectStageName }

func (collectStage) Run(ctx context.Context, cfg *Config) Result {
	if cfg == nil {
		return Result{Name: collectStageName, OK: false, Message: msgNilConfig}
	}
	if cfg.Output.BundleDir == "" {
		return Result{Name: collectStageName, OK: false, Message: "missing bundle dir"}
	}

	prefix := cfg.prefix()
	remoteArchive := prefix + "/tmp/amnis-testbench-diag.tar.gz"
	cmd := fmt.Sprintf("%s collect -o %s && %s status",
		shellQuote(prefix+"/bin/amnis"), shellQuote(remoteArchive), shellQuote(prefix+"/bin/amnis"))
	out, err := sshExec(ctx, cfg, cmd)
	if err != nil {
		return Result{Name: collectStageName, OK: false, Message: fmt.Sprintf("collect failed: %v (%s)", err, out)}
	}

	localArchive := filepath.Join(cfg.Output.BundleDir, "amnis-diag-dump.tar.gz")
	if err := scpGetFile(ctx, cfg, remoteArchive, localArchive); err != nil {
		return Result{Name: collectStageName, OK: false, Message: fmt.Sprintf("fetch archive failed: %v", err)}
	}
	_, _ = sshExec(ctx, cfg, "rm -f "+shellQuote(remoteArchive))
	return Result{Name: collectStageName, OK: true, Message: out}
}
