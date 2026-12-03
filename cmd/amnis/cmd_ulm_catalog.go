package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

func renderULMCatalogJSON(cfg *config.AmnisConfig) error {
	active := make(map[string]bool)
	if cfg != nil {
		for _, p := range cfg.ULM.Providers {
			active[p.ID] = true
		}
	}
	type item struct {
		catalog.Entry
		Enabled bool `json:"enabled"`
	}
	entries := catalog.MustLoad().All()
	out := make([]item, 0, len(entries))
	for i := range entries {
		e := entries[i]
		out = append(out, item{Entry: e, Enabled: active[e.ID]})
	}
	return writeJSON(os.Stdout, out)
}

func renderULMCatalog(cfg *config.AmnisConfig) error {
	active := make(map[string]bool)
	if cfg != nil {
		for _, p := range cfg.ULM.Providers {
			active[p.ID] = true
		}
	}

	entries := catalog.MustLoad().All()
	_, _ = fmt.Fprintf(os.Stdout, "\n  %s %s %s %s\n",
		tui.Gray(tui.PadRight("ID", 20)),
		tui.Gray(tui.PadRight("CATEGORY", 10)),
		tui.Gray(tui.PadRight("ROUTE", 7)),
		tui.Gray("DESCRIPTION"))
	_, _ = fmt.Fprintln(os.Stdout, "  "+tui.Gray(strings.Repeat("─", 74)))
	for i := range entries {
		e := &entries[i]
		mark := tui.Gray("○")
		if active[e.ID] {
			mark = tui.Green("●")
		}
		routeLabel := tui.Cyan(tui.PadRight(fmt.Sprintf("r%d", e.RouteID), 7))
		if e.RouteID == 0 {
			routeLabel = tui.Amber(tui.PadRight("bypass", 7))
		}
		_, _ = fmt.Fprintf(os.Stdout, "%s %s %s %s %s\n",
			mark,
			tui.Bold(tui.PadRight(e.ID, 20)),
			tui.Gray(tui.PadRight(e.Category, 10)),
			routeLabel,
			tui.Truncate(e.Description, 34))
	}
	_, _ = fmt.Fprintf(os.Stdout, "\n  %s\n\n", tui.Gray("● = enabled · enable with: amnis ulm add-list <id>"))
	return nil
}

func resolveULMAddListArgs(args []string) (id, name, source string, routeID uint32, err error) {
	var bypass bool
	pos := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--bypass" || a == "-bypass" {
			bypass = true
			continue
		}
		pos = append(pos, a)
	}
	if len(pos) < 1 {
		return "", "", "", 1, errors.New("usage: amnis ulm add-list <catalog-id> | amnis ulm add-list <id> <url|path> [--bypass]")
	}
	id = strings.TrimSpace(pos[0])
	if len(pos) == 1 {
		entry, ok := catalog.MustLoad().ByID(id)
		if !ok {
			return "", "", "", 1, fmt.Errorf("ulm: %q is not in built-in catalog; provide an explicit URL or file path: amnis ulm add-list %s <url|path>", id, id)
		}
		rid := entry.RouteID
		if bypass {
			rid = 0
		}
		return entry.ID, entry.Name, entry.EffectiveSource(), rid, nil
	}
	rid := uint32(1)
	if bypass {
		rid = 0
	}
	return id, id, ulm.NormalizeListURL(strings.TrimSpace(pos[1])), rid, nil
}

func runULMUpdate(ctx context.Context, args []string, cfg *config.AmnisConfig, ulmGuard ulm.StreamFetcher, l *logger.Logger) error {
	fs := flag.NewFlagSet("ulm update", flag.ContinueOnError)
	var feedURL string
	fs.StringVar(&feedURL, "feed-url", "", "Custom OTA list feed manifest URL")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	cat := catalog.MustLoad()
	var targetIDs []string
	if cfg != nil {
		for _, p := range cfg.ULM.Providers {
			if e, ok := cat.ByID(p.ID); ok && e.Kind == catalog.KindBuiltin {
				targetIDs = append(targetIDs, e.ID)
			}
		}
	}

	updated, err := cat.UpdateFromFeed(ctx, ulmGuard, strings.TrimSpace(feedURL), targetIDs, nil)
	if err != nil {
		return err
	}
	if err := syncULMProviders(ctx, cfg, ulmGuard, l); err != nil {
		return err
	}
	restartIfDaemonRunning()
	return renderULMOutput("  " + tui.BadgeOK(fmt.Sprintf("OTA catalog feed checked: %d built-in list(s) updated.", updated)))
}

func renderULMList(cfg *config.AmnisConfig) error {
	_, _ = fmt.Fprintf(os.Stdout, "\n  %s %s %s\n",
		tui.Gray(tui.PadRight("ID", 18)),
		tui.Gray(tui.PadRight("NAME", 24)),
		tui.Gray("SOURCE"))
	_, _ = fmt.Fprintln(os.Stdout, "  "+tui.Gray(strings.Repeat("─", 74)))
	for _, p := range cfg.ULM.Providers {
		_, _ = fmt.Fprintf(os.Stdout, "  %s %s %s\n",
			tui.Bold(tui.PadRight(p.ID, 18)),
			tui.PadRight(p.Name, 24),
			tui.Gray(tui.Truncate(p.URL, 30)))
	}
	if data, err := os.ReadFile(customDomainsPath); err == nil && strings.TrimSpace(string(data)) != "" {
		_, _ = fmt.Fprintf(os.Stdout, "\n  %s\n%s\n", tui.Gray("Custom entries ("+customDomainsPath+"):"), string(data))
	}
	_, _ = fmt.Fprintln(os.Stdout)
	return nil
}

func renderULMOutput(msg string) error {
	_, _ = fmt.Fprintln(os.Stdout, msg)
	return nil
}

func syncULMProviders(ctx context.Context, cfg *config.AmnisConfig, ulmGuard ulm.StreamFetcher, l *logger.Logger) error {
	if cfg == nil || ulmGuard == nil {
		return nil
	}
	ensureBuiltInAIList(ctx, cfg, l)
	coord := newULMCoordinator(cfg, ulmGuard, l)
	return coord.RefreshAll(ctx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) })
}
