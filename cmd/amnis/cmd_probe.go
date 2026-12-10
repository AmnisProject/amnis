// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/tui"
	"github.com/AmnisProject/amnis/internal/sysctx"
)

const (
	defaultProbeMode = config.DefaultDNSMode
	probePIDPath     = pathPIDFile
)

func runProbe(ctx context.Context, args []string, cfg *config.AmnisConfig, netMgr netstack.Manager, ulmGuard ulm.StreamFetcher, l *logger.Logger) error {
	fs := flag.NewFlagSet("probe", flag.ContinueOnError)
	var traceDomain string
	var asJSON bool
	fs.StringVar(&traceDomain, "trace", "", "Trace a domain across ULM, DNS micro-proxy, and kernel IPSet")
	fs.BoolVar(&asJSON, "json", false, "Output structured JSON (with --trace)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if traceDomain != "" {
		return runProbeTrace(ctx, traceDomain, asJSON, cfg, netMgr, ulmGuard, l)
	}

	l.Info("executing system inventory", "op", "probe")
	sc := sysctx.Get()
	if sc == nil {
		l.Warn("RCI unavailable: rendering partial system info", "op", "probe")
		renderPartialProbe(cfg, l)
		return nil
	}
	renderProbe(cfg, sc)
	return nil
}

func runProbeTrace(ctx context.Context, domain string, asJSON bool, cfg *config.AmnisConfig, netMgr netstack.Manager, ulmGuard ulm.StreamFetcher, l *logger.Logger) error {
	coord := newULMCoordinator(cfg, ulmGuard, l)
	_ = coord.Boot(ctx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) })

	var matchedList string
	matchFn := func(d string) (ulm.RouteID, bool) {
		id, src, ok := coord.MatchDomainSource(d)
		if ok {
			matchedList = src
		}
		return id, ok
	}
	var listFn func(context.Context, string) ([]string, error)
	if netMgr != nil {
		listFn = netMgr.IPSet().List
	}

	res := diag.TraceDomain(ctx, cfg, domain, matchFn, listFn)
	res.ListName = matchedList
	if asJSON {
		return writeJSON(os.Stdout, res)
	}
	renderProbeTrace(&res)
	return nil
}

func renderProbeTrace(res *diag.ProbeTraceResult) {
	fmt.Println(tui.Banner("AMNIS DOMAIN TRACE", res.Domain))
	actionUpper := strings.ToUpper(res.ULMAction)
	actionStyled := tui.Gray(actionUpper + " (Direct WAN)")
	switch actionUpper {
	case "TUNNEL", "UNLOCK":
		actionStyled = tui.BadgeOK(fmt.Sprintf("%s (route_id=%d)", actionUpper, res.RouteID))
	case "BYPASS":
		actionStyled = tui.BadgeWarn("BYPASS (Direct WAN override)")
	}
	fmt.Println(tui.KV("ULM Verdict", actionStyled))
	if res.ListName != "" {
		fmt.Println(tui.KV("Matched List", tui.BoldCyan(res.ListName)))
	}
	if res.IPSetName != "" {
		fmt.Println(tui.KV("Target IPSet", tui.BoldCyan(res.IPSetName)))
	}
	fmt.Println(tui.KV("DNS Proxy", fmt.Sprintf("%s %s", res.DNSAddr, tui.Gray(fmt.Sprintf("(%dms)", res.LatencyMs)))))
	if res.DNSError != "" {
		fmt.Println(tui.KV("DNS Error", tui.BadgeErr(res.DNSError)))
	} else {
		ips := strings.Join(res.ResolvedIPs, ", ")
		if ips == "" {
			ips = "(none)"
		}
		fmt.Println(tui.KV("Resolved A", tui.Bold(tui.Truncate(ips, 50))))
		fmt.Println(tui.KV("Resolved AAAA", strconv.Itoa(res.AAAACount)))
	}
	if res.IPSetName != "" {
		hitsStr := fmt.Sprintf("%d / %d (%s)", len(res.IPSetHits), len(res.ResolvedIPs), tui.Truncate(strings.Join(res.IPSetHits, ", "), 36))
		if len(res.ResolvedIPs) > 0 && len(res.IPSetHits) == 0 {
			fmt.Println(tui.KV("IPSet Hits", tui.BadgeWarn(hitsStr+" · not yet cached in kernel")))
		} else {
			fmt.Println(tui.KV("IPSet Hits", tui.BadgeOK(hitsStr)))
		}
	}
	fmt.Println()
}

func renderPartialProbe(cfg *config.AmnisConfig, l *logger.Logger) {
	prober := platform.NewProber(l)
	kver, _ := prober.GetKernelVersion()
	hostname, _ := prober.GetHostname()
	caps := prober.RunFullProbe()

	fmt.Println(tui.Banner("AMNIS SYSTEM PROBE", "Partial Inventory (Keenetic RCI :79 unavailable)"))
	fmt.Println(tui.KV("Kernel Version", tui.Bold(kver)))
	fmt.Println(tui.KV("Hostname", tui.Bold(hostname)))
	fmt.Println(tui.Section("", "HARDWARE CAPABILITIES"))
	fmt.Println(tui.KV("TCP BBR", probeCapBadge(caps.BBR, "")))
	fmt.Println(tui.KV("PPE / HW Accel", probeCapBadge(caps.PPE, caps.PPEType)))
	fmt.Println(tui.KV("Filogic WED", probeCapBadge(caps.WED, "")))
	fmt.Println(tui.KV("Nftables Flowtable", probeCapBadge(caps.Flowtable, "")))

	fmt.Println(tui.Section("", "SERVICE STATE"))
	probePort := probeListenPort(cfg)
	pidAlive := isProcessAlive(resolvePIDFile())
	printProbeLine("DNS Bridge port", strconv.Itoa(probePort), probePort > 0)
	printProbeLine("NDM hook", filepath.Base(dnsHookPath()), fileExists(dnsHookPath()))
	printProbeLine("Service", filepath.Base(serviceScriptPath), fileExists(serviceScriptPath))
	printProbeLine("Daemon PID", filepath.Base(resolvePIDFile()), pidAlive)
	fmt.Println()
}

func probeCapBadge(ok bool, extra string) string {
	if ok {
		if extra != "" {
			return tui.BadgeOK("SUPPORTED (" + extra + ")")
		}
		return tui.BadgeOK("SUPPORTED")
	}
	return tui.Gray("not detected")
}

func renderProbe(cfg *config.AmnisConfig, sc *sysctx.SystemContext) {
	if sc.Registry != nil {
		_ = sc.Registry.Refresh(context.Background())
	}
	sc.RenderTable()

	fmt.Println("\n[+] Security Gate Status:")
	fmt.Printf("    - Secure DNS (DoH) support: %v\n", statusEmoji(sc.HasDOH()))
	fmt.Printf("    - Native Wireguard support: %v\n", statusEmoji(sc.HasWireguard()))
	fmt.Printf("    - Hardware Acceleration (PPE): %v\n", statusEmoji(sc.Capabilities.PPE))

	fmt.Println("\n[+] Service State:")
	mode := probeModeFromEnv()
	probePort := probeListenPort(cfg)
	pidAlive := isProcessAlive(resolvePIDFile())
	printProbeLine("DNS Bridge port", strconv.Itoa(probePort), probePort > 0)
	printProbeLine("NDM hook", filepath.Base(dnsHookPath()), fileExists(dnsHookPath()))
	printProbeLine("Service", filepath.Base(serviceScriptPath), fileExists(serviceScriptPath))
	printProbeLine("Daemon PID", filepath.Base(resolvePIDFile()), pidAlive)
	printProbeLine("Env file", filepath.Base(amnisEnvPath), fileExists(amnisEnvPath))
	printProbeLine("Operation mode", mode, fileExists(amnisEnvPath))
}

func printProbeLine(label, value string, ok bool) {
	status := "MISSING"
	if ok {
		status = "OK"
	}
	fmt.Printf("%-16s %-20s [%s]\n", label, value, status)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func dnsHookPath() string { return netfilterHookPath }

func probeModeFromEnv() string {
	data, err := os.ReadFile(amnisEnvPath)
	if err != nil {
		return defaultProbeMode
	}
	for _, line := range strings.Split(string(data), "\n") {
		if val, ok := strings.CutPrefix(line, "AMNIS_MODE="); ok {
			return strings.TrimSpace(val)
		}
	}
	return defaultProbeMode
}

func probeListenPort(cfg *config.AmnisConfig) int {
	if cfg != nil && cfg.DNS.ListenPort > 0 {
		return cfg.DNS.ListenPort
	}
	return config.DefaultListenPort
}
