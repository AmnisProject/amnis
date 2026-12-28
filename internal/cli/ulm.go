// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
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
		return runULMAddDomain(ctx, args[1:], customPath, mgr, ulmGuard, l, opts.OnReload)
	case "remove-domain", "rm-domain", "del-domain":
		return runULMRemoveDomain(ctx, args[1:], customPath, mgr, ulmGuard, l, opts.OnReload)
	case "catalog":
		if HasFlag(args[1:], "--json") {
			return renderULMCatalogJSON(cfg)
		}
		return renderULMCatalog(cfg)
	case "add-list":
		return runULMAddList(ctx, args[1:], mgr, ulmGuard, l, opts.OnReload)
	case "update":
		return runULMUpdate(ctx, args[1:], cfg, mgr, ulmGuard, l, opts.OnReload)
	case "remove-list", "rm-list", "del-list":
		return runULMRemoveList(ctx, args[1:], mgr, ulmGuard, l, opts.OnReload)
	case "sync":
		if catalog.MustLoad().MigrateBuiltinProviderPaths(mgr, l) && mgr != nil {
			cfg = mgr.Get()
		}
		if err := syncULMProviders(ctx, cfg, ulmGuard, l); err != nil {
			return err
		}
		callReload(opts.OnReload)
		return renderULMOutput("  " + termui.BadgeOK("ULM lists synchronized and reloaded."))
	default:
		return fmt.Errorf("unknown ulm command: %s (expected list|catalog|add-domain|remove-domain|add-list|remove-list|sync|update)", args[0])
	}
}

func runULMAddDomain(ctx context.Context, args []string, customPath string, mgr *config.Manager, ulmGuard ulm.StreamFetcher, l *logger.Logger, onReload func()) error {
	if err := RejectUnknownFlags(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			RenderLines("Usage: amnis ulm add-domain <domain-or-cidr>")
			return nil
		}
		return err
	}
	if len(args) < 1 {
		return errors.New("usage: amnis ulm add-domain <domain-or-cidr>")
	}
	if err := addCustomDomain(args[0], customPath, mgr); err != nil {
		return err
	}
	_ = syncULMProviders(ctx, mgr.Get(), ulmGuard, l)
	callReload(onReload)
	return renderULMOutput("  " + termui.BadgeOK("Added custom entry: "+args[0]))
}

func runULMRemoveDomain(ctx context.Context, args []string, customPath string, mgr *config.Manager, ulmGuard ulm.StreamFetcher, l *logger.Logger, onReload func()) error {
	if err := RejectUnknownFlags(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			RenderLines("Usage: amnis ulm remove-domain <domain-or-cidr>")
			return nil
		}
		return err
	}
	if len(args) < 1 {
		return errors.New("usage: amnis ulm remove-domain <domain-or-cidr>")
	}
	if err := removeCustomDomain(args[0], customPath); err != nil {
		return err
	}
	_ = syncULMProviders(ctx, mgr.Get(), ulmGuard, l)
	callReload(onReload)
	return renderULMOutput("  " + termui.BadgeOK("Removed custom entry: "+args[0]))
}

func runULMAddList(ctx context.Context, args []string, mgr *config.Manager, ulmGuard ulm.StreamFetcher, l *logger.Logger, onReload func()) error {
	id, name, rawURL, routeID, err := resolveULMAddListArgs(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			RenderLines("Usage: amnis ulm add-list <catalog-id> | amnis ulm add-list <id> <url|path> [--bypass]")
			return nil
		}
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
	callReload(onReload)
	return renderULMOutput("  " + termui.BadgeOK("Enabled ULM list: "+id))
}

func runULMRemoveList(ctx context.Context, args []string, mgr *config.Manager, ulmGuard ulm.StreamFetcher, l *logger.Logger, onReload func()) error {
	if err := RejectUnknownFlags(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			RenderLines("Usage: amnis ulm remove-list <id>")
			return nil
		}
		return err
	}
	if len(args) < 1 {
		return errors.New("usage: amnis ulm remove-list <id>")
	}
	id := strings.TrimSpace(args[0])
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
	callReload(onReload)
	return renderULMOutput("  " + termui.BadgeOK("Removed ULM list: "+id))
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
	for line := range strings.SplitSeq(string(existing), "\n") {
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
