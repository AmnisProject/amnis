// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package diag

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
)

// ValidateKeeneticMangle verifies that iptables -t mangle -S snapshots contain active
// AMNIS_MANGLE marking rules, a PREROUTING jump, and (when configured) populated AMNIS_S2S rules.
func ValidateKeeneticMangle(mangleOut, preroutingOut, s2sOut, ipsetName string, expectS2S bool) error {
	if ipsetName == "" {
		ipsetName = config.DefaultIPSetName
	}

	hasMarkRule := false
	hasS2SJump := false
	for raw := range strings.SplitSeq(mangleOut, "\n") {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "-A AMNIS_MANGLE ") {
			continue
		}
		if strings.Contains(line, "--match-set "+ipsetName+" ") && strings.Contains(line, "-j MARK") {
			hasMarkRule = true
		}
		if strings.HasSuffix(line, "-j AMNIS_S2S") || strings.Contains(line, " -j AMNIS_S2S ") {
			hasS2SJump = true
		}
	}
	if !hasMarkRule {
		return errors.New("AMNIS_MANGLE chain is empty or missing mark rules (NDM flush drift)")
	}

	if !chainHasJump(preroutingOut, "-A PREROUTING ", "AMNIS_MANGLE") {
		return errors.New("PREROUTING missing jump to AMNIS_MANGLE (NDM flush drift)")
	}

	if expectS2S {
		if !hasS2SJump {
			return errors.New("AMNIS_MANGLE missing jump to AMNIS_S2S (NDM flush drift)")
		}
		hasS2SRule := false
		for raw := range strings.SplitSeq(s2sOut, "\n") {
			if strings.HasPrefix(strings.TrimSpace(raw), "-A AMNIS_S2S ") {
				hasS2SRule = true
				break
			}
		}
		if !hasS2SRule {
			return errors.New("AMNIS_S2S chain is empty (NDM flush drift)")
		}
	}
	return nil
}

// ValidateKeeneticS2SInbound verifies that filter/AMNIS_FORWARD jumps to AMNIS_S2S_IN
// and AMNIS_S2S_IN contains active scoped ACCEPT rules when inbound S2S is enabled.
func ValidateKeeneticS2SInbound(forwardOut, s2sInOut string, expectInbound bool) error {
	if !expectInbound {
		return nil
	}
	if !chainHasJump(forwardOut, "-A AMNIS_FORWARD ", "AMNIS_S2S_IN") {
		return errors.New("AMNIS_FORWARD missing jump to AMNIS_S2S_IN (NDM filter flush drift)")
	}
	for raw := range strings.SplitSeq(s2sInOut, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "-A AMNIS_S2S_IN ") && strings.Contains(line, "-j ACCEPT") {
			return nil
		}
	}
	return errors.New("AMNIS_S2S_IN chain is empty (NDM filter flush drift)")
}

// ValidateKeeneticForwardJump verifies that the root filter/FORWARD chain jumps into AMNIS_FORWARD.
func ValidateKeeneticForwardJump(sysForwardOut string) error {
	if !chainHasJump(sysForwardOut, "-A FORWARD ", "AMNIS_FORWARD") {
		return errors.New("FORWARD missing jump to AMNIS_FORWARD (NDM filter flush drift)")
	}
	return nil
}

// ValidateKeeneticS2SRouterInput verifies INPUT -> AMNIS_INPUT -> AMNIS_S2S_ROUTER_IN ACCEPT rules.
func ValidateKeeneticS2SRouterInput(sysInputOut, amnisInputOut, routerInOut string, expect bool) error {
	if !expect {
		return nil
	}
	if !chainHasJump(sysInputOut, "-A INPUT ", "AMNIS_INPUT") {
		return errors.New("INPUT missing jump to AMNIS_INPUT (NDM filter flush drift)")
	}
	if !chainHasJump(amnisInputOut, "-A AMNIS_INPUT ", "AMNIS_S2S_ROUTER_IN") {
		return errors.New("AMNIS_INPUT missing jump to AMNIS_S2S_ROUTER_IN (NDM filter flush drift)")
	}
	for raw := range strings.SplitSeq(routerInOut, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "-A AMNIS_S2S_ROUTER_IN ") && strings.Contains(line, "-j ACCEPT") {
			return nil
		}
	}
	return errors.New("AMNIS_S2S_ROUTER_IN chain is empty (NDM filter flush drift)")
}

func chainHasJump(out, prefix, target string) bool {
	for raw := range strings.SplitSeq(out, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, prefix) &&
			(strings.HasSuffix(line, "-j "+target) || strings.Contains(line, " -j "+target+" ")) {
			return true
		}
	}
	return false
}

// CheckKeeneticMangleDrift inspects live iptables mangle and S2S inbound filter chains and
// returns a non-nil error if NDM flushed AMNIS_MANGLE, PREROUTING jump, AMNIS_S2S, AMNIS_FORWARD, or AMNIS_INPUT.
func CheckKeeneticMangleDrift(ctx context.Context, cfg *config.AmnisConfig) error {
	ipsetName := config.DefaultIPSetName
	if pols := config.ActiveRoutePolicies(cfg); len(pols) > 0 && pols[0].IPSetName != "" {
		ipsetName = pols[0].IPSetName
	}
	expectS2S := hasConfiguredS2S(cfg)

	mangleOut, err := exec.CommandContext(ctx, "iptables", "-w", "-t", "mangle", "-S", "AMNIS_MANGLE").Output()
	if err != nil {
		return fmt.Errorf("AMNIS_MANGLE chain missing: %w", err)
	}
	preOut, err := exec.CommandContext(ctx, "iptables", "-w", "-t", "mangle", "-S", "PREROUTING").Output()
	if err != nil {
		return fmt.Errorf("read PREROUTING mangle chain: %w", err)
	}
	var s2sOut []byte
	if expectS2S {
		s2sOut, err = exec.CommandContext(ctx, "iptables", "-w", "-t", "mangle", "-S", "AMNIS_S2S").Output()
		if err != nil {
			return errors.New("AMNIS_S2S chain missing (NDM flush drift)")
		}
	}
	if err := ValidateKeeneticMangle(string(mangleOut), string(preOut), string(s2sOut), ipsetName, expectS2S); err != nil {
		return err
	}
	if hasConfiguredS2SInbound(cfg) {
		sysFwdOut, sfErr := exec.CommandContext(ctx, "iptables", "-w", "-t", "filter", "-S", "FORWARD").Output()
		if sfErr != nil {
			return fmt.Errorf("read FORWARD filter chain: %w", sfErr)
		}
		if err := ValidateKeeneticForwardJump(string(sysFwdOut)); err != nil {
			return err
		}
		fwdOut, fErr := exec.CommandContext(ctx, "iptables", "-w", "-t", "filter", "-S", "AMNIS_FORWARD").Output()
		if fErr != nil {
			return errors.New("AMNIS_FORWARD chain missing (NDM filter flush drift)")
		}
		inOut, iErr := exec.CommandContext(ctx, "iptables", "-w", "-t", "filter", "-S", "AMNIS_S2S_IN").Output()
		if iErr != nil {
			return errors.New("AMNIS_S2S_IN chain missing (NDM filter flush drift)")
		}
		if err := ValidateKeeneticS2SInbound(string(fwdOut), string(inOut), true); err != nil {
			return err
		}
	}
	if hasConfiguredS2SRouterInput(cfg) {
		sysInOut, siErr := exec.CommandContext(ctx, "iptables", "-w", "-t", "filter", "-S", "INPUT").Output()
		if siErr != nil {
			return fmt.Errorf("read INPUT filter chain: %w", siErr)
		}
		amnisInOut, aiErr := exec.CommandContext(ctx, "iptables", "-w", "-t", "filter", "-S", "AMNIS_INPUT").Output()
		if aiErr != nil {
			return errors.New("AMNIS_INPUT chain missing (NDM filter flush drift)")
		}
		routerInOut, rErr := exec.CommandContext(ctx, "iptables", "-w", "-t", "filter", "-S", "AMNIS_S2S_ROUTER_IN").Output()
		if rErr != nil {
			return errors.New("AMNIS_S2S_ROUTER_IN chain missing (NDM filter flush drift)")
		}
		if err := ValidateKeeneticS2SRouterInput(string(sysInOut), string(amnisInOut), string(routerInOut), true); err != nil {
			return err
		}
	}
	return nil
}

func hasConfiguredS2SRouterInput(cfg *config.AmnisConfig) bool {
	if cfg == nil {
		return false
	}
	for _, r := range cfg.Network.SiteToSiteSubnets {
		if strings.TrimSpace(r.CIDR) != "" && r.AllowRouterInput {
			return true
		}
	}
	return false
}

func hasConfiguredS2S(cfg *config.AmnisConfig) bool {
	if cfg == nil {
		return false
	}
	for _, r := range cfg.Network.SiteToSiteSubnets {
		if strings.TrimSpace(r.CIDR) != "" {
			return true
		}
	}
	return false
}

func hasConfiguredS2SInbound(cfg *config.AmnisConfig) bool {
	if cfg == nil {
		return false
	}
	for _, r := range cfg.Network.SiteToSiteSubnets {
		if strings.TrimSpace(r.CIDR) != "" && r.IsInboundAllowed() {
			return true
		}
	}
	return false
}

func checkFirewallTable(ctx context.Context, cfg *config.AmnisConfig) (string, error) {
	if platform.DefaultPaths().Platform == "openwrt" {
		out, err := exec.CommandContext(ctx, "nft", "list", "table", "inet", "amnis").Output()
		if err != nil {
			return "nft inet amnis", err
		}
		if !strings.Contains(string(out), "prerouting") {
			return "nft inet amnis", errors.New("nft table inet amnis missing prerouting chain")
		}
		return "nft inet amnis", nil
	}
	return "AMNIS_MANGLE", CheckKeeneticMangleDrift(ctx, cfg)
}
