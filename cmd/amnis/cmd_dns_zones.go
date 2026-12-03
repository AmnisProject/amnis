package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

func configureDNSBridge(bridge *dns.AmnisDNSBridge, cfg *config.AmnisConfig, listenPort int) {
	bridge.SetListenPort(listenPort)
	bridge.SetDisableIPv6(cfg.Network.DisableIPv6)
	bridge.SetAllowPlaintextFallback(cfg.DNS.AllowPlaintextFallback)
	if cfg.DNS.LocalUpstream != "" {
		bridge.SetUpstreamAddr(cfg.DNS.LocalUpstream)
	}
	bridge.SetBuiltInDoH(cfg.DNS.BuiltInDoH, cfg.DNS.Upstreams)
	bridge.SetSplitZones(cfg.DNS.SplitZones)
}

func runDNSZone(args []string, cfg *config.AmnisConfig, mgr *config.Manager) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis dns zone <list|add|del> [options]",
			"  list [--json]                Show private Split-DNS zones",
			"  add <domain> <ip[:port]>     Route domain & subdomains to a private DNS upstream",
			"  del <domain>                 Remove a private Split-DNS zone",
		)
		return nil
	}
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		var zones []config.SplitDNSZone
		if cfg != nil {
			zones = cfg.DNS.SplitZones
		}
		if hasFlag(args, "--json") {
			if zones == nil {
				zones = []config.SplitDNSZone{}
			}
			return writeJSON(os.Stdout, zones)
		}
		return renderDNSZonesTable(zones)
	}

	switch args[0] {
	case "add":
		return runDNSZoneAdd(args[1:], mgr)
	case "del", "rm":
		return runDNSZoneDel(args[1:], mgr)
	default:
		return fmt.Errorf("unknown dns zone command: %s (expected list|add|del)", args[0])
	}
}

func runDNSZoneAdd(args []string, mgr *config.Manager) error {
	if len(args) < 2 {
		return errors.New("usage: amnis dns zone add <domain> <ip[:port]>")
	}
	norm, err := config.NormalizeSplitDNSZone(config.SplitDNSZone{
		Domain:   args[0],
		Upstream: args[1],
	})
	if err != nil {
		return err
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		for i, existing := range c.DNS.SplitZones {
			if existing.Domain == norm.Domain {
				c.DNS.SplitZones[i] = norm
				return nil
			}
		}
		c.DNS.SplitZones = append(c.DNS.SplitZones, norm)
		return nil
	}); err != nil {
		return err
	}
	restartIfDaemonRunning()
	renderLines("  " + tui.BadgeOK(fmt.Sprintf("Configured Split-DNS zone *.%s -> %s", norm.Domain, norm.Upstream)))
	return nil
}

func runDNSZoneDel(args []string, mgr *config.Manager) error {
	if len(args) < 1 {
		return errors.New("usage: amnis dns zone del <domain>")
	}
	norm, err := config.NormalizeSplitDNSZone(config.SplitDNSZone{
		Domain:   args[0],
		Upstream: "127.0.0.1:53",
	})
	if err != nil {
		return err
	}
	removed := false
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		kept := make([]config.SplitDNSZone, 0, len(c.DNS.SplitZones))
		for _, z := range c.DNS.SplitZones {
			if z.Domain == norm.Domain {
				removed = true
				continue
			}
			kept = append(kept, z)
		}
		if !removed {
			return fmt.Errorf("split-DNS zone %q not found", norm.Domain)
		}
		c.DNS.SplitZones = kept
		return nil
	}); err != nil {
		return err
	}
	restartIfDaemonRunning()
	renderLines("  " + tui.BadgeOK("Removed Split-DNS zone "+norm.Domain))
	return nil
}

func renderDNSZonesTable(zones []config.SplitDNSZone) error {
	lines := []string{tui.Section("", "PRIVATE SPLIT-DNS ZONES")}
	if len(zones) == 0 {
		lines = append(lines, "  "+tui.Gray("No private Split-DNS zones configured."))
		renderLines(lines...)
		return nil
	}
	for _, z := range zones {
		lines = append(lines, tui.KV("*."+z.Domain, z.Upstream))
	}
	renderLines(lines...)
	return nil
}
