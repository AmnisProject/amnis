// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"fmt"
)

const (
	preflightStageName = "preflight"
	installStageName   = "install"
	probeStageName     = "probe"
	startStageName     = "start"
	teardownStageName  = "teardown"
)

type preflightStage struct{}

func (preflightStage) Name() string { return preflightStageName }

func (preflightStage) Run(ctx context.Context, cfg *Config) Result {
	if cfg == nil {
		return Result{Name: preflightStageName, OK: false, Message: msgNilConfig}
	}
	if cfg.Target.Host == "" || cfg.Target.User == "" || cfg.Target.Key == "" {
		return Result{Name: preflightStageName, OK: false, Message: "missing target credentials"}
	}
	if cfg.Target.SingleTarget && len(cfg.Scenarios) == 0 {
		return Result{Name: preflightStageName, OK: false, Message: "single-target run requires scenarios"}
	}
	p := cfg.prefix()
	cmd := fmt.Sprintf("uname -m && test -d %s && mkdir -p %s %s %s",
		shellQuote(p+"/bin"), shellQuote(p+"/etc/amnis"), shellQuote(p+"/var/amnis"), shellQuote(p+"/tmp"))
	out, err := sshExec(ctx, cfg, cmd)
	if err != nil {
		return Result{Name: preflightStageName, OK: false, Message: fmt.Sprintf("ssh preflight failed: %v (%s)", err, out)}
	}
	return Result{Name: preflightStageName, OK: true, Message: fmt.Sprintf("target=%s arch=%s", cfg.Target.Host, out)}
}

type installStage struct{}

func (installStage) Name() string { return installStageName }

func (installStage) Run(ctx context.Context, cfg *Config) Result {
	if cfg == nil {
		return Result{Name: installStageName, OK: false, Message: msgNilConfig}
	}
	if cfg.Artefacts.Preset == "" {
		return Result{Name: installStageName, OK: false, Message: "missing preset"}
	}
	p := cfg.prefix()
	cmd := fmt.Sprintf("%s setup --preset %s", shellQuote(p+"/bin/amnis"), shellQuote(p+"/etc/amnis/preset.json"))
	out, err := sshExec(ctx, cfg, cmd)
	if err != nil {
		return Result{Name: installStageName, OK: false, Message: fmt.Sprintf("install failed: %v (%s)", err, out)}
	}
	return Result{Name: installStageName, OK: true, Message: out}
}

type probeStage struct{}

func (probeStage) Name() string { return probeStageName }

func (probeStage) Run(ctx context.Context, cfg *Config) Result {
	if cfg == nil {
		return Result{Name: probeStageName, OK: false, Message: msgNilConfig}
	}
	cmd := shellQuote(cfg.prefix()+"/bin/amnis") + " probe"
	out, err := sshExec(ctx, cfg, cmd)
	if err != nil {
		return Result{Name: probeStageName, OK: false, Message: fmt.Sprintf("probe failed: %v (%s)", err, out)}
	}
	return Result{Name: probeStageName, OK: true, Message: out}
}

type startStage struct{}

func (startStage) Name() string { return startStageName }

func (startStage) Run(ctx context.Context, cfg *Config) Result {
	if cfg == nil {
		return Result{Name: startStageName, OK: false, Message: msgNilConfig}
	}
	if !cfg.Target.SingleTarget {
		return Result{Name: startStageName, OK: false, Message: "expected single-target mode"}
	}
	initBin := shellQuote(cfg.prefix() + "/etc/init.d/S96amnis")
	cmd := initBin + " start && sleep 2 && test -f /var/run/amnis.pid && ipset list amnis_unlock >/dev/null"
	out, err := sshExec(ctx, cfg, cmd)
	if err != nil {
		return Result{Name: startStageName, OK: false, Message: fmt.Sprintf("start failed: %v (%s)", err, out)}
	}
	return Result{Name: startStageName, OK: true, Message: out}
}

type teardownStage struct{}

func (teardownStage) Name() string { return teardownStageName }

func (teardownStage) Run(ctx context.Context, cfg *Config) Result {
	if cfg == nil {
		return Result{Name: teardownStageName, OK: false, Message: msgNilConfig}
	}
	p := cfg.prefix()
	bin := shellQuote(p + "/bin/amnis")
	hook := shellQuote(p + "/etc/ndm/netfilter.d/100-amnis-dns")
	initScript := shellQuote(p + "/etc/init.d/S96amnis")
	cmd := fmt.Sprintf("if [ -x %s ]; then %s service uninstall --full; fi && ! test -f %s && ! test -f %s",
		bin, bin, hook, initScript)
	out, err := sshExec(ctx, cfg, cmd)
	if err != nil {
		return Result{Name: teardownStageName, OK: false, Message: fmt.Sprintf("teardown failed: %v (%s)", err, out)}
	}
	return Result{Name: teardownStageName, OK: true, Message: out}
}
