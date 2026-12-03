package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
)

func runDNS(args []string, app *App) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis dns <list|add|del|zone> [options]",
			"  list [--json]                      Show DoH upstreams & Split-DNS zones",
			"  add <name> <https://.../dns-query> Add a trusted DoH upstream",
			"  del <name>                         Remove a DoH upstream",
			"  zone <list|add|del> ...            Manage private Split-DNS zones",
		)
		return nil
	}
	cfg, mgr := app.config()
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		if hasFlag(args, "--json") {
			return writeJSON(os.Stdout, cfg.DNS)
		}
		renderLines(kvLine("Listen Port", fmt.Sprintf("127.0.0.1:%d", cfg.DNS.ListenPort)))
		for _, u := range cfg.DNS.Upstreams {
			renderLines(kvLine("DoH "+u.Name, u.URL))
		}
		for _, z := range cfg.DNS.SplitZones {
			renderLines(kvLine("Zone *."+z.Domain, z.Upstream))
		}
		return nil
	}

	switch args[0] {
	case "add":
		if len(args) < 3 {
			return errors.New("usage: amnis dns add <name> <https://.../dns-query>")
		}
		u, err := url.Parse(args[2])
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return fmt.Errorf("dns add: invalid HTTPS DoH URL %q", args[2])
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			c.DNS.Upstreams = append(c.DNS.Upstreams, config.DoHServer{
				Name: strings.TrimSpace(args[1]), Host: u.Hostname(), URL: args[2],
			})
			return nil
		}); err != nil {
			return err
		}
		renderLines("  " + badgeOK("Added DoH upstream: "+args[1]))
		return nil

	case "del", "rm":
		if len(args) < 2 {
			return errors.New("usage: amnis dns del <name>")
		}
		target := strings.TrimSpace(args[1])
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			kept := make([]config.DoHServer, 0, len(c.DNS.Upstreams))
			for _, u := range c.DNS.Upstreams {
				if !strings.EqualFold(u.Name, target) {
					kept = append(kept, u)
				}
			}
			c.DNS.Upstreams = kept
			return nil
		}); err != nil {
			return err
		}
		renderLines("  " + badgeOK("Removed DoH upstream: "+target))
		return nil

	case "zone":
		return runDNSZone(args[1:], cfg, mgr)

	default:
		return fmt.Errorf("unknown dns subcommand: %s", args[0])
	}
}

func runDNSZone(args []string, cfg *config.AmnisConfig, mgr *config.Manager) error {
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		if hasFlag(args, "--json") {
			return writeJSON(os.Stdout, cfg.DNS.SplitZones)
		}
		for _, z := range cfg.DNS.SplitZones {
			renderLines(kvLine("*."+z.Domain, z.Upstream))
		}
		return nil
	}
	switch args[0] {
	case "add":
		if len(args) < 3 {
			return errors.New("usage: amnis dns zone add <domain> <ip[:port]>")
		}
		norm, err := config.NormalizeSplitDNSZone(config.SplitDNSZone{Domain: args[1], Upstream: args[2]})
		if err != nil {
			return err
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			for i, z := range c.DNS.SplitZones {
				if z.Domain == norm.Domain {
					c.DNS.SplitZones[i] = norm
					return nil
				}
			}
			c.DNS.SplitZones = append(c.DNS.SplitZones, norm)
			return nil
		}); err != nil {
			return err
		}
		renderLines("  " + badgeOK(fmt.Sprintf("Configured Split-DNS zone *.%s -> %s", norm.Domain, norm.Upstream)))
		return nil

	case "del", "rm":
		if len(args) < 2 {
			return errors.New("usage: amnis dns zone del <domain>")
		}
		norm, err := config.NormalizeSplitDNSZone(config.SplitDNSZone{Domain: args[1], Upstream: "127.0.0.1:53"})
		if err != nil {
			return err
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			kept := make([]config.SplitDNSZone, 0, len(c.DNS.SplitZones))
			for _, z := range c.DNS.SplitZones {
				if z.Domain != norm.Domain {
					kept = append(kept, z)
				}
			}
			c.DNS.SplitZones = kept
			return nil
		}); err != nil {
			return err
		}
		renderLines("  " + badgeOK("Removed Split-DNS zone: "+norm.Domain))
		return nil

	default:
		return fmt.Errorf("unknown dns zone subcommand: %s", args[0])
	}
}
