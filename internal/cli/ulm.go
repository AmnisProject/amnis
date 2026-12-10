// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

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
	"github.com/AmnisProject/amnis/internal/platform/termui"
)

// ULMOptions supplies optional overrides for ULM CLI operations.
type ULMOptions struct {
	CustomDomainsPath string
	OnReload          func()
}

func resolveCustomDomainsPath(opts ULMOptions) string {
	if opts.CustomDomainsPath != "" {
		return opts.CustomDomainsPath
	}
	return platform.DefaultPaths().CustomDomainsFile
}

// RunULM dispatches Unlock List Manager 2.0 subcommands identically across Keenetic and OpenWrt.
func RunULM(
	ctx context.Context,
	args []string,
	cfg *config.AmnisConfig,
	mgr *config.Manager,
	ulmGuard ulm.StreamFetcher,
	l *logger.Logger,
	opts ULMOptions,
) error {
	if len(args) > 0 && IsHelpFlag(args[0]) {
		RenderLines(
			"Usage: amnis ulm <list|catalog|add-list|remove-list|add-domain|remove-domain|sync|update>",
			"  list [--json] | catalog [--json]  Show active lists or built-in ULM 2.0 catalog",
			"  add-list <id> [url] | remove-list <id>  Manage provider lists & reload",
			"  add-domain / remove-domain <entry>      Manage custom domains or IPv4 CIDRs",
			"  sync | update [--feed-url URL]          Refresh lists or fetch SHA-256 OTA updates",
		)
		return nil
	}
	customPath := resolveCustomDomainsPath(opts)
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		if HasFlag(args, "--json") {
			return WriteJSON(os.Stdout, cfg.ULM.Providers)
		}
		return renderULMList(cfg, customPath)
	}

	switch args[0] {
	case "add-domain":
		if len(args) < 2 {
			return errors.New("usage: amnis ulm add-domain <domain-or-cidr>")
		}
		if err := addCustomDomain(args[1], customPath, mgr); err != nil {
			return err
		}
		_ = syncULMProviders(ctx, mgr.Get(), ulmGuard, l)
		callReload(opts.OnReload)
		return renderULMOutput("  " + termui.BadgeOK("Added custom entry: "+args[1]))

	case "remove-domain", "rm-domain", "del-domain":
		if len(args) < 2 {
			return errors.New("usage: amnis ulm remove-domain <domain-or-cidr>")
		}
		if err := removeCustomDomain(args[1], customPath); err != nil {
			return err
		}
		_ = syncULMProviders(ctx, mgr.Get(), ulmGuard, l)
		callReload(opts.OnReload)
		return renderULMOutput("  " + termui.BadgeOK("Removed custom entry: "+args[1]))

	case "catalog":
		if HasFlag(args[1:], "--json") {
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
				ID: id, Name: name, URL: rawURL, RouteID: routeID,
			})
			return nil
		}); err != nil {
			return err
		}
		SyncBuiltInLists(ctx, mgr.Get(), l)
		_ = syncULMProviders(ctx, mgr.Get(), ulmGuard, l)
		callReload(opts.OnReload)
		return renderULMOutput("  " + termui.BadgeOK("Enabled ULM list: "+id))

	case "update":
		return runULMUpdate(ctx, args[1:], cfg, ulmGuard, l, opts.OnReload)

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
		callReload(opts.OnReload)
		return renderULMOutput("  " + termui.BadgeOK("Removed ULM list: "+id))

	case "sync":
		if err := syncULMProviders(ctx, cfg, ulmGuard, l); err != nil {
			return err
		}
		callReload(opts.OnReload)
		return renderULMOutput("  " + termui.BadgeOK("ULM lists synchronized and reloaded."))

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

// AddCustomDomain validates and appends a domain or IPv4 CIDR to customPath and registers custom-local.
func AddCustomDomain(entry, customPath string, mgr *config.Manager) error {
	return addCustomDomain(entry, customPath, mgr)
}

// RemoveCustomDomain removes a custom domain or IPv4 CIDR entry from customPath.
func RemoveCustomDomain(domain, customPath string) error {
	return removeCustomDomain(domain, customPath)
}

func addCustomDomain(entry, customPath string, mgr *config.Manager) error {
	d, err := validateCustomEntry(entry)
	if err != nil {
		return err
	}
	existing, _ := os.ReadFile(customPath)
	var lines []string
	for _, line := range strings.Split(string(existing), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.EqualFold(trimmed, d) {
			return ensureCustomProvider(customPath, mgr)
		}
		lines = append(lines, trimmed)
	}
	lines = append(lines, d)
	if err := atomicfs.WriteFile(customPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	return ensureCustomProvider(customPath, mgr)
}

func ensureCustomProvider(customPath string, mgr *config.Manager) error {
	return mgr.Update(func(c *config.AmnisConfig) error {
		for _, p := range c.ULM.Providers {
			if p.ID == "custom-local" {
				return nil
			}
		}
		c.ULM.Providers = append(c.ULM.Providers, config.ProviderConfig{
			ID: "custom-local", Name: "Custom Local Domains", URL: customPath, RouteID: 1,
		})
		return nil
	})
}

func removeCustomDomain(domain, customPath string) error {
	d := strings.ToLower(strings.TrimSpace(domain))
	existing, err := os.ReadFile(customPath)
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
	return atomicfs.WriteFile(customPath, []byte(content), 0o644)
}
