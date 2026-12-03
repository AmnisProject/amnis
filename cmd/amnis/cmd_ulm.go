package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

var customDomainsPath = platform.DefaultPaths().CustomDomainsFile

// runULM dispatches Unlock List Manager subcommands.
func runULM(ctx context.Context, args []string, cfg *config.AmnisConfig, mgr *config.Manager, ulmGuard ulm.StreamFetcher, l *logger.Logger) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis ulm <list|catalog|add-list|remove-list|add-domain|remove-domain|sync|update>",
			"  list [--json] | catalog [--json]  Show active lists or built-in ULM 2.0 catalog",
			"  add-list <id> [url] | remove-list <id>  Manage provider lists & reload",
			"  add-domain / remove-domain <entry>      Manage custom domains or IPv4 CIDRs",
			"  sync | update [--feed-url URL]          Refresh lists or fetch SHA-256 OTA updates",
		)
		return nil
	}
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		if hasFlag(args, "--json") {
			return writeJSON(os.Stdout, cfg.ULM.Providers)
		}
		return renderULMList(cfg)
	}

	switch args[0] {
	case "add-domain":
		if len(args) < 2 {
			return errors.New("usage: amnis ulm add-domain <domain-or-cidr>")
		}
		if err := addCustomDomain(args[1], mgr); err != nil {
			return err
		}
		_ = syncULMProviders(ctx, mgr.Get(), ulmGuard, l)
		restartIfDaemonRunning()
		return renderULMOutput("  " + tui.BadgeOK("Added custom entry: "+args[1]))

	case "remove-domain", "rm-domain", "del-domain":
		if len(args) < 2 {
			return errors.New("usage: amnis ulm remove-domain <domain-or-cidr>")
		}
		if err := removeCustomDomain(args[1]); err != nil {
			return err
		}
		_ = syncULMProviders(ctx, mgr.Get(), ulmGuard, l)
		restartIfDaemonRunning()
		return renderULMOutput("  " + tui.BadgeOK("Removed custom entry: "+args[1]))

	case "catalog":
		if hasFlag(args[1:], "--json") {
			return renderULMCatalogJSON(cfg)
		}
		return renderULMCatalog(cfg)

	case "add-list":
		id, name, rawURL, routeID, err := resolveULMAddListArgs(args[1:])
		if err != nil {
			return err
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			for i := range c.ULM.Providers {
				if c.ULM.Providers[i].ID == id {
					c.ULM.Providers[i].Name = name
					c.ULM.Providers[i].URL = rawURL
					c.ULM.Providers[i].RouteID = routeID
					return nil
				}
			}
			c.ULM.Providers = append(c.ULM.Providers, config.ProviderConfig{
				ID:      id,
				Name:    name,
				URL:     rawURL,
				RouteID: routeID,
			})
			return nil
		}); err != nil {
			return err
		}
		ensureBuiltInAIList(ctx, mgr.Get(), l)
		_ = syncULMProviders(ctx, mgr.Get(), ulmGuard, l)
		restartIfDaemonRunning()
		return renderULMOutput("  " + tui.BadgeOK("Enabled ULM list: "+id))

	case "update":
		return runULMUpdate(ctx, args[1:], cfg, ulmGuard, l)

	case "remove-list", "rm-list", "del-list":
		if len(args) < 2 {
			return errors.New("usage: amnis ulm remove-list <id>")
		}
		id := strings.TrimSpace(args[1])
		removed := false
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			kept := make([]config.ProviderConfig, 0, len(c.ULM.Providers))
			for _, p := range c.ULM.Providers {
				if p.ID == id {
					removed = true
					continue
				}
				kept = append(kept, p)
			}
			c.ULM.Providers = kept
			return nil
		}); err != nil {
			return err
		}
		if !removed {
			return fmt.Errorf("ulm: provider list %q not found", id)
		}
		_ = syncULMProviders(ctx, mgr.Get(), ulmGuard, l)
		restartIfDaemonRunning()
		return renderULMOutput("  " + tui.BadgeOK("Removed ULM list: "+id))

	case "sync":
		if err := syncULMProviders(ctx, cfg, ulmGuard, l); err != nil {
			return err
		}
		restartIfDaemonRunning()
		return renderULMOutput("  " + tui.BadgeOK("ULM lists synchronized and reloaded."))

	default:
		return fmt.Errorf("unknown ulm command: %s (expected list|catalog|add-domain|remove-domain|add-list|remove-list|sync|update)", args[0])
	}
}

func validateCustomEntry(raw string) (string, error) {
	d := strings.ToLower(strings.TrimSpace(raw))
	if d == "" {
		return "", errors.New("ulm: entry cannot be empty")
	}
	if strings.ContainsAny(d, " \t\r\n/\\;|&$`") {
		// Allow CIDR slash only if it parses cleanly as IPv4 CIDR.
		if ip, _, err := net.ParseCIDR(d); err == nil && ip.To4() != nil {
			return d, nil
		}
		return "", fmt.Errorf("ulm: invalid domain or IPv4 CIDR %q", raw)
	}
	if ip := net.ParseIP(d); ip != nil && ip.To4() != nil {
		return d, nil
	}
	if !strings.Contains(d, ".") || strings.HasPrefix(d, ".") || strings.HasSuffix(d, ".") {
		return "", fmt.Errorf("ulm: invalid domain %q", raw)
	}
	return d, nil
}

func addCustomDomain(entry string, mgr *config.Manager) error {
	d, err := validateCustomEntry(entry)
	if err != nil {
		return err
	}

	existing, _ := os.ReadFile(customDomainsPath)
	var lines []string
	for _, line := range strings.Split(string(existing), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.EqualFold(trimmed, d) {
			return ensureCustomProvider(mgr)
		}
		lines = append(lines, trimmed)
	}
	lines = append(lines, d)
	if err := atomicfs.WriteFile(customDomainsPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	return ensureCustomProvider(mgr)
}

func ensureCustomProvider(mgr *config.Manager) error {
	return mgr.Update(func(c *config.AmnisConfig) error {
		for _, p := range c.ULM.Providers {
			if p.ID == "custom-local" {
				return nil
			}
		}
		c.ULM.Providers = append(c.ULM.Providers, config.ProviderConfig{
			ID:      "custom-local",
			Name:    "Custom Local Domains",
			URL:     customDomainsPath,
			RouteID: 1,
		})
		return nil
	})
}

func removeCustomDomain(domain string) error {
	d := strings.ToLower(strings.TrimSpace(domain))
	existing, err := os.ReadFile(customDomainsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	var kept []string
	for _, line := range strings.Split(string(existing), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.EqualFold(trimmed, d) {
			kept = append(kept, trimmed)
		}
	}
	content := ""
	if len(kept) > 0 {
		content = strings.Join(kept, "\n") + "\n"
	}
	return atomicfs.WriteFile(customDomainsPath, []byte(content), 0o644)
}

func newULMCoordinator(cfg *config.AmnisConfig, ulmGuard ulm.StreamFetcher, l *logger.Logger) *ulm.Coordinator {
	cache := ulm.NewCacheManager(cfg.ULM.CacheDir, l.Logger)
	coord := ulm.NewCoordinator(
		ulm.NewRadixEngine(l.Logger),
		ulm.NewL3Engine(),
		ulm.NewFetcher(ulmGuard, l.Logger),
		ulm.NewNormalizer(),
		cache,
		l.Logger,
	)
	for _, pc := range cfg.ULM.Providers {
		coord.RegisterProvider(&ulm.Provider{
			ID:      pc.ID,
			Name:    pc.Name,
			URL:     pc.URL,
			RouteID: ulm.RouteID(pc.RouteID),
			Tags:    pc.Tags,
		})
	}
	return coord
}
