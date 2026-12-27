// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const (
	devicesChain     = "AMNIS_DEVICES"
	devDirectIPSet   = "amnis_dev_direct"
	devFullIPSetBase = "amnis_dev_full"

	// BackendXTMac indicates native iptables -m mac --mac-source matching.
	BackendXTMac = "xt_mac"
	// BackendIPSet indicates hash:ip src ipset fallback when xt_mac is unavailable.
	BackendIPSet = "ipset"
)

func (m *iptablesManager) supportsMACMatch(ctx context.Context) bool {
	m.mu.Lock()
	probe := m.macMatchProbe
	m.mu.Unlock()
	if probe != nil {
		return probe(ctx)
	}
	f, err := os.Open("/proc/net/ip_tables_matches")
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "mac" {
			return true
		}
	}
	return false
}

// ApplyDeviceRules atomically refreshes the AMNIS_DEVICES subchain without disrupting AMNIS_MANGLE.
// Direct-only devices ACCEPT out of mangle (bypassing amnis_unlock); full-VPN devices set fwmark.
func (m *iptablesManager) ApplyDeviceRules(ctx context.Context, ipset IPSetManager, rules []DeviceRule) (string, error) {
	var backend string
	err := m.retryOnChainFlush(ctx, "firewall-devices", func() error {
		var applyErr error
		backend, applyErr = m.applyDeviceRulesOnce(ctx, ipset, rules)
		return applyErr
	})
	return backend, err
}

func (m *iptablesManager) applyDeviceRulesOnce(ctx context.Context, ipset IPSetManager, rules []DeviceRule) (string, error) {
	_ = m.run(ctx, "-t", tableMangle, "-N", devicesChain)
	if err := m.run(ctx, "-t", tableMangle, "-F", devicesChain); err != nil {
		return "", fmt.Errorf("firewall: flush %s: %w", devicesChain, err)
	}

	useMAC := m.supportsMACMatch(ctx)
	backend := BackendIPSet
	if useMAC {
		backend = BackendXTMac
	}
	if len(rules) == 0 {
		return backend, nil
	}

	if useMAC {
		if err := m.applyDeviceRulesMAC(ctx, rules); err != nil {
			return backend, err
		}
	} else {
		if err := m.applyDeviceRulesIPSet(ctx, ipset, rules); err != nil {
			return backend, err
		}
	}

	m.log.Info("applied per-device mangle policies",
		slog.String(logger.KeyOp, "firewall-devices"),
		slog.String(logger.KeyMode, backend),
		slog.Int(logger.KeyRuleCount, len(rules)))
	return backend, nil
}

func (m *iptablesManager) applyDeviceRulesMAC(ctx context.Context, rules []DeviceRule) error {
	// Pass 1: Direct Only rules take precedence and exit the mangle table immediately.
	for _, r := range rules {
		if r.Mode != "direct" || r.MAC == "" {
			continue
		}
		if err := m.run(ctx, "-t", tableMangle, "-A", devicesChain,
			"-m", "mac", "--mac-source", r.MAC, "-j", "ACCEPT"); err != nil {
			return fmt.Errorf("firewall: direct mac rule %s: %w", r.MAC, err)
		}
	}
	// Pass 2: Full VPN rules mark unmarked packets with the device's route fwmark.
	for _, r := range rules {
		if r.Mode != "full_vpn" || r.MAC == "" || r.Fwmark == 0 {
			continue
		}
		markMask := fmt.Sprintf("0x%x/%s", r.Fwmark, markMaskHex)
		if err := m.run(ctx, "-t", tableMangle, "-A", devicesChain,
			"-m", "mark", "--mark", "0x0/"+markMaskHex,
			"-m", "mac", "--mac-source", r.MAC,
			"-j", "MARK", "--set-xmark", markMask); err != nil {
			return fmt.Errorf("firewall: full_vpn mac rule %s: %w", r.MAC, err)
		}
	}
	return nil
}

func (m *iptablesManager) applyDeviceRulesIPSet(ctx context.Context, ipset IPSetManager, rules []DeviceRule) error {
	if ipset == nil {
		return fmt.Errorf("firewall: ipset manager required for %s fallback", BackendIPSet)
	}

	var directIPs []string
	fullByMark := make(map[uint32][]string)
	routeByMark := make(map[uint32]uint32)
	for _, r := range rules {
		if r.IP == "" {
			continue
		}
		switch r.Mode {
		case "direct":
			directIPs = append(directIPs, r.IP)
		case "full_vpn":
			if r.Fwmark == 0 {
				continue
			}
			fullByMark[r.Fwmark] = append(fullByMark[r.Fwmark], r.IP)
			routeByMark[r.Fwmark] = r.RouteID
		}
	}

	if len(directIPs) > 0 {
		if err := syncDeviceIPSet(ctx, ipset, devDirectIPSet, directIPs); err != nil {
			return err
		}
		if err := m.run(ctx, "-t", tableMangle, "-A", devicesChain,
			"-m", "set", "--match-set", devDirectIPSet, "src", "-j", "ACCEPT"); err != nil {
			return fmt.Errorf("firewall: direct ipset rule: %w", err)
		}
	}

	marks := make([]uint32, 0, len(fullByMark))
	for mk := range fullByMark {
		marks = append(marks, mk)
	}
	slices.Sort(marks)

	for _, mk := range marks {
		setName := devFullIPSetBase
		if rid := routeByMark[mk]; rid > 1 {
			setName = fmt.Sprintf("%s_%d", devFullIPSetBase, rid)
		}
		if err := syncDeviceIPSet(ctx, ipset, setName, fullByMark[mk]); err != nil {
			return err
		}
		markMask := fmt.Sprintf("0x%x/%s", mk, markMaskHex)
		if err := m.run(ctx, "-t", tableMangle, "-A", devicesChain,
			"-m", "mark", "--mark", "0x0/"+markMaskHex,
			"-m", "set", "--match-set", setName, "src",
			"-j", "MARK", "--set-xmark", markMask); err != nil {
			return fmt.Errorf("firewall: full_vpn ipset rule %s: %w", setName, err)
		}
	}
	return nil
}

func syncDeviceIPSet(ctx context.Context, ipset IPSetManager, name string, ips []string) error {
	exists, err := ipset.Exists(ctx, name)
	if err != nil || !exists {
		if cErr := ipset.Create(ctx, name, "hash:ip"); cErr != nil {
			return fmt.Errorf("firewall: create device ipset %s: %w", name, cErr)
		}
	} else if fErr := ipset.Flush(ctx, name); fErr != nil {
		return fmt.Errorf("firewall: flush device ipset %s: %w", name, fErr)
	}
	if err := ipset.AddBatch(ctx, name, ips); err != nil {
		return fmt.Errorf("firewall: populate device ipset %s: %w", name, err)
	}
	return nil
}
