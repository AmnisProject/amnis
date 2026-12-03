package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
)

func runULM(ctx context.Context, args []string, app *App) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis ulm <catalog|list|add-list|remove-list|update> [options]",
			"  catalog [--json]            Show built-in ULM 2.0 curated catalog",
			"  list [--json]               Show active unlock/bypass list providers",
			"  add-list <catalog-id>       Enable a curated list from the catalog",
			"  remove-list <id>            Remove an active list provider",
			"  update [--feed-url URL]     Fail-closed SHA-256 OTA list update",
		)
		return nil
	}
	cfg, mgr := app.config()
	cat := catalog.MustLoad()
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		if hasFlag(args, "--json") {
			return writeJSON(os.Stdout, cfg.ULM.Providers)
		}
		for _, p := range cfg.ULM.Providers {
			renderLines(kvLine(p.ID, fmt.Sprintf("route=%d · %s", p.RouteID, p.Name)))
		}
		return nil
	}

	switch args[0] {
	case "catalog":
		entries := cat.All()
		if hasFlag(args, "--json") {
			return writeJSON(os.Stdout, entries)
		}
		for i := range entries {
			e := &entries[i]
			renderLines(kvLine(e.ID, fmt.Sprintf("[%s] route=%d · %s", e.Category, e.RouteID, e.Name)))
		}
		return nil

	case "add-list":
		if len(args) < 2 {
			return errors.New("usage: amnis ulm add-list <catalog-id>")
		}
		entry, ok := cat.ByID(args[1])
		if !ok {
			return fmt.Errorf("ulm: catalog list %q not found", args[1])
		}
		if entry.Kind == catalog.KindBuiltin {
			if err := cat.SyncBuiltin(ctx, entry.ID, ""); err != nil {
				return err
			}
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			for _, p := range c.ULM.Providers {
				if p.ID == entry.ID {
					return nil
				}
			}
			c.ULM.Providers = append(c.ULM.Providers, config.ProviderConfig{
				ID:      entry.ID,
				Name:    entry.Name,
				URL:     entry.EffectiveSource(),
				RouteID: entry.RouteID,
				Tags:    []string{entry.Category},
			})
			return nil
		}); err != nil {
			return err
		}
		renderLines("  " + badgeOK("Enabled ULM list: "+entry.ID))
		return nil

	case "remove-list", "del-list":
		if len(args) < 2 {
			return errors.New("usage: amnis ulm remove-list <id>")
		}
		target := args[1]
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			kept := make([]config.ProviderConfig, 0, len(c.ULM.Providers))
			for _, p := range c.ULM.Providers {
				if p.ID != target {
					kept = append(kept, p)
				}
			}
			c.ULM.Providers = kept
			return nil
		}); err != nil {
			return err
		}
		renderLines("  " + badgeOK("Removed ULM list: "+target))
		return nil

	case "update":
		fs := flag.NewFlagSet("ulm update", flag.ContinueOnError)
		var feedURL string
		fs.StringVar(&feedURL, "feed-url", "", "Override SHA-256 OTA list feed base URL")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		ids := make([]string, 0, len(cfg.ULM.Providers))
		for _, p := range cfg.ULM.Providers {
			ids = append(ids, p.ID)
		}
		updated, err := cat.UpdateFromFeed(ctx, app.astGuard(), feedURL, ids, nil)
		if err != nil {
			return err
		}
		renderLines("  " + badgeOK(fmt.Sprintf("OTA list update complete (%d list(s) updated)", updated)))
		return nil

	default:
		return fmt.Errorf("unknown ulm subcommand: %s", args[0])
	}
}
