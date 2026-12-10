// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/platform/deploy"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
)

func (w *SetupWizard) runInteractiveHardeningAndFinalize() error {
	writeln(w.out, Section("[4/4]", "ROUTER HARDENING & ACTIVATION"))
	writeln(w.out, Gray("  Configure DNS leak protection and IPv6 hardening:"))
	writeln(w.out)

	disIPv6, err := w.promptYesNo("Disable IPv6 stack & strip AAAA records (prevents dual-stack leaks)", true)
	if err != nil {
		return err
	}
	w.state.DisableIPv6 = disIPv6

	forceDoH, err := w.promptYesNo("Force Trusted DoH upstreams & mute ISP DNS", true)
	if err != nil {
		return err
	}
	w.state.ForceDoH = forceDoH

	for {
		localDNS, readErr := w.readLine(fmt.Sprintf("  Optional Local DNS / AdGuard Home IP:port [%s]: ", Cyan("Enter to skip")))
		if readErr != nil {
			return readErr
		}
		trimmed := strings.TrimSpace(localDNS)
		if trimmed == "" || isValidHostOrHostPort(trimmed) {
			w.state.LocalDNSUpstream = trimmed
			break
		}
		writeln(w.out, "  "+BadgeErr("Invalid DNS address: expected IP (e.g. 192.168.1.2) or IP:port (e.g. 127.0.0.1:5354)."))
	}

	writeln(w.out)
	writeln(w.out, Section("", "CONFIGURATION SUMMARY"))
	if w.state.AuditReport != nil {
		writeln(w.out, KV("Target Segment", Bold(w.state.AuditReport.SelectedBridge)))
	}
	if w.state.SelectedProfile != nil {
		writeln(w.out, KV("VPN Profile", BoldGreen(w.state.SelectedProfile.Name)))
	}
	if w.state.Relay != nil && w.state.Relay.Enabled {
		writeln(w.out, KV("Cascade Relay", Cyan(w.state.Relay.Endpoint())))
	}
	writeln(w.out, KV("IPv6 / DoH Guard", fmt.Sprintf("%s / %s", enabledBadge(w.state.DisableIPv6), enabledBadge(w.state.ForceDoH))))
	writeln(w.out)

	applyNow, err := w.promptYesNo("Apply configuration and activate Amnis service now", true)
	if err != nil {
		return err
	}
	if !applyNow {
		return ErrSetupAborted
	}

	writeln(w.out)
	writeln(w.out, BoldAmber("  Applying configuration and restarting Amnis service..."))

	if err := saveAndActivateSetup(w.ctx, w.state, w.mgr); err != nil {
		return fmt.Errorf("failed to finalize setup: %w", err)
	}

	writeln(w.out)
	writeln(w.out, Banner("SETUP COMPLETE", "Amnis is active and registered as a system service"))
	if w.state.AuditReport != nil {
		writeln(w.out, KV("Target Segment", Bold(w.state.AuditReport.SelectedBridge)))
	}
	if w.state.SelectedProfile != nil {
		writeln(w.out, KV("Active VPN", BoldGreen(w.state.SelectedProfile.Name)))
	}
	if w.state.Relay != nil && w.state.Relay.Enabled {
		writeln(w.out, KV("Cascade Relay", Cyan(w.state.Relay.Endpoint())))
	}
	ulmCount := 0
	for _, on := range w.state.SelectedULMs {
		if on {
			ulmCount++
		}
	}
	writeln(w.out, KV("ULM Routing Lists", fmt.Sprintf("%d list(s) active", ulmCount)))
	writeln(w.out, KV("IPv6 Leak Guard", enabledBadge(w.state.DisableIPv6)))
	writeln(w.out, KV("Trusted DoH Guard", enabledBadge(w.state.ForceDoH)))
	if w.state.LocalDNSUpstream != "" {
		writeln(w.out, KV("Local DNS (AGH)", Cyan(w.state.LocalDNSUpstream)))
	}
	writeln(w.out)
	writef(w.out, "  Run %s to inspect live tunnel, PBR, and DNS health.\n", BoldCyan("amnis status"))
	return nil
}

func saveAndActivateSetup(ctx context.Context, state *SetupContext, mgr *config.Manager) error {
	marketplace := ULMMarketplace()
	ulmIDs := make([]string, 0, len(state.SelectedULMs))
	for _, t := range marketplace {
		if state.SelectedULMs[t.ID] {
			ulmIDs = append(ulmIDs, t.ID)
		}
	}

	plan := &setup.Plan{
		ULMProviderIDs:   ulmIDs,
		Relay:            state.Relay,
		DisableIPv6:      state.DisableIPv6,
		ForceDoH:         state.ForceDoH,
		LocalDNSUpstream: state.LocalDNSUpstream,
		DeployRuntime:    state.AuditReport != nil,
		StartService:     state.AuditReport != nil,
	}
	if state.SelectedProfile != nil {
		plan.VPNProfile = state.SelectedProfile.Name
	}
	if state.AuditReport != nil {
		plan.Bridge = state.AuditReport.SelectedBridge
	}

	paths := platform.DefaultPaths()
	svc := setup.NewService(setup.Deps{
		ConfigMgr: mgr,
		EnvPath:   paths.EnvFile,
		InstallHook: func(hCtx context.Context, spec setup.HookSpec) error {
			return keenetic.InstallNDMHook(hCtx, keenetic.HookConfig{
				Bridge:   spec.Bridge,
				Port:     spec.Port,
				Mode:     spec.Mode,
				VPNIface: spec.VPNIface,
			})
		},
		DeployInit: deploy.InitScript,
		StartService: func(sCtx context.Context) error {
			if _, statErr := os.Stat(paths.InitScript); statErr == nil {
				if startErr := exec.CommandContext(sCtx, paths.InitScript, "restart").Run(); startErr != nil {
					return fmt.Errorf("failed to restart init service: %w", startErr)
				}
			}
			return nil
		},
	})
	_, err := svc.Apply(ctx, plan)
	return err
}

func enabledBadge(on bool) string {
	if on {
		return BadgeOK("ENABLED")
	}
	return Gray("DISABLED")
}

func isValidHostOrHostPort(val string) bool {
	return setup.IsValidHostOrHostPort(val)
}
