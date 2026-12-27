// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/termui"
)

// RunDNS dispatches DNS DoH upstream, hardening, and Split-DNS zone subcommands.
func RunDNS(args []string, cfg *config.AmnisConfig, mgr *config.Manager, onReload func()) error {
	if len(args) > 0 && IsHelpFlag(args[0]) {
		RenderLines(
			"Usage: amnis dns <list|add|del|doh|doh-builtin|quic|zone> [options]",
			"  list [--json]                     Show DNS hardening & configured DoH upstreams",
			"  add <https://url> [--name label]  Add a trusted DoH upstream and reload daemon",
			"  del <name-or-url>                 Remove a DoH upstream and reload daemon",
			"  doh <on|off>                      Toggle Force Trusted DoH enforcement",
			"  doh-builtin <on|off>              Toggle built-in Go RFC 8484 DoH client",
			"  quic <on|off>                     Toggle QUIC (UDP/443) block on VPN (SmartTube/YouTube fix)",
			"  zone <list|add|del>               Manage private Split-DNS zones",
		)
		return nil
	}
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		if HasFlag(args, "--json") {
			if cfg == nil {
				return WriteJSON(os.Stdout, config.DNSConfig{})
			}
			return WriteJSON(os.Stdout, cfg.DNS)
		}
		return renderDNSTable(cfg)
	}

	switch args[0] {
	case "add":
		return runDNSAdd(args[1:], mgr, onReload)
	case "del", "rm":
		return runDNSDel(args[1:], mgr, onReload)
	case "doh":
		return runDNSToggle(args[1:], "doh", mgr, onReload)
	case "doh-builtin":
		return runDNSToggle(args[1:], "doh-builtin", mgr, onReload)
	case "quic":
		return runDNSToggle(args[1:], "quic", mgr, onReload)
	case "zone":
		return runDNSZone(args[1:], cfg, mgr, onReload)
	default:
		return fmt.Errorf("unknown dns command: %s (expected list|add|del|doh|doh-builtin|quic|zone)", args[0])
	}
}

func runDNSToggle(args []string, feature string, mgr *config.Manager, onReload func()) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: amnis dns %s <on|off>", feature)
	}
	var enabled bool
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case "on", "true", "1", "enable":
		enabled = true
	case "off", "false", "0", "disable":
		enabled = false
	default:
		return fmt.Errorf("usage: amnis dns %s <on|off>", feature)
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		switch feature {
		case "doh":
			c.DNS.ForceDoH = enabled
		case "doh-builtin":
			c.DNS.BuiltInDoH = enabled
		default:
			c.Network.BlockQUIC = enabled
		}
		return nil
	}); err != nil {
		return err
	}
	callReload(onReload)
	state := "OFF"
	if enabled {
		state = "ON"
	}
	RenderLines("  " + termui.BadgeOK(fmt.Sprintf("Updated %s = %s", strings.ToUpper(feature), state)))
	return nil
}

func runDNSAdd(args []string, mgr *config.Manager, onReload func()) error {
	addCmd := flag.NewFlagSet("dns add", flag.ContinueOnError)
	var name, source string
	addCmd.StringVar(&name, "name", "", "Custom name for the upstream")
	var flagArgs []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			flagArgs = append(flagArgs, args[i])
			if (args[i] == "--name" || args[i] == "-name") && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
			continue
		}
		if source == "" {
			source = args[i]
		}
	}
	if err := addCmd.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if source == "" {
		return errors.New("usage: amnis dns add <https://doh-url> [--name name]")
	}
	parsed, err := url.Parse(source)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return fmt.Errorf("invalid DoH upstream URL (expected https://...): %q", source)
	}
	if name == "" {
		name = parsed.Hostname()
	}
	duplicate := false
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		for _, u := range c.DNS.Upstreams {
			if u.URL == source {
				duplicate = true
				return nil
			}
		}
		c.DNS.Upstreams = append(c.DNS.Upstreams, config.DoHServer{Name: name, URL: source})
		return nil
	}); err != nil {
		return err
	}
	if duplicate {
		RenderLines("  " + termui.BadgeWarn("DoH upstream already configured: "+source))
		return nil
	}
	callReload(onReload)
	RenderLines("  " + termui.BadgeOK(fmt.Sprintf("Added DoH upstream: %s (%s)", name, source)))
	return nil
}

func runDNSDel(args []string, mgr *config.Manager, onReload func()) error {
	if err := RejectUnknownFlags(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			RenderLines("Usage: amnis dns del <name-or-url>")
			return nil
		}
		return err
	}
	if len(args) < 1 {
		return errors.New("usage: amnis dns del <name-or-url>")
	}
	target := args[0]
	removed := false
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		kept := c.DNS.Upstreams[:0]
		for _, u := range c.DNS.Upstreams {
			if u.Name == target || u.URL == target {
				removed = true
				continue
			}
			kept = append(kept, u)
		}
		c.DNS.Upstreams = kept
		return nil
	}); err != nil {
		return err
	}
	if !removed {
		return fmt.Errorf("DNS upstream %q not found", target)
	}
	callReload(onReload)
	RenderLines("  " + termui.BadgeOK("Removed DoH upstream: "+target))
	return nil
}

func renderDNSTable(cfg *config.AmnisConfig) error {
	termui.Writeln(os.Stdout, termui.Section("", "DNS MICRO-PROXY & DOH UPSTREAMS"))
	if cfg != nil {
		termui.Writeln(os.Stdout, termui.KV("Listen Port", fmt.Sprintf("127.0.0.1:%d (%s)", cfg.DNS.ListenPort, termui.Bold(cfg.DNS.Mode))))
		termui.Writeln(os.Stdout, termui.KV("ForceDoH / IPv6", fmt.Sprintf("ForceDoH=%v · DisableIPv6=%v", cfg.DNS.ForceDoH, cfg.Network.DisableIPv6)))
		if cfg.DNS.LocalUpstream != "" {
			termui.Writeln(os.Stdout, termui.KV("Local Upstream", termui.BoldCyan(cfg.DNS.LocalUpstream)))
		}
	}
	termui.Writef(os.Stdout, "\n  %s %s\n", termui.Gray(termui.PadRight("NAME", 20)), termui.Gray(termui.PadRight("URL", 52)))
	termui.Writeln(os.Stdout, "  "+termui.Gray(strings.Repeat("─", 74)))
	if cfg == nil || len(cfg.DNS.Upstreams) == 0 {
		termui.Writeln(os.Stdout, "  "+termui.Gray("No custom DoH upstreams (using built-in defaults when ForceDoH=true)."))
	} else {
		for _, s := range cfg.DNS.Upstreams {
			termui.Writef(os.Stdout, "  %s %s\n", termui.Bold(termui.PadRight(s.Name, 20)), termui.Truncate(s.URL, 52))
		}
	}
	termui.Writeln(os.Stdout)
	return nil
}
