// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/termui"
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
	return WriteJSON(os.Stdout, out)
}

func renderULMCatalog(cfg *config.AmnisConfig) error {
	active := make(map[string]bool)
	if cfg != nil {
		for _, p := range cfg.ULM.Providers {
			active[p.ID] = true
		}
	}

	entries := catalog.MustLoad().All()
	termui.Writef(os.Stdout, "\n  %s %s %s %s\n",
		termui.Gray(termui.PadRight("ID", 20)),
		termui.Gray(termui.PadRight("CATEGORY", 10)),
		termui.Gray(termui.PadRight("ROUTE", 7)),
		termui.Gray("DESCRIPTION"))
	termui.Writeln(os.Stdout, "  "+termui.Gray(strings.Repeat("─", 74)))
	for i := range entries {
		e := &entries[i]
		mark := termui.Gray("○")
		if active[e.ID] {
			mark = termui.Green("●")
		}
		routeLabel := termui.Cyan(termui.PadRight(fmt.Sprintf("r%d", e.RouteID), 7))
		if e.RouteID == 0 {
			routeLabel = termui.Amber(termui.PadRight("bypass", 7))
		}
		termui.Writef(os.Stdout, "%s %s %s %s %s\n",
			mark,
			termui.Bold(termui.PadRight(e.ID, 20)),
			termui.Gray(termui.PadRight(e.Category, 10)),
			routeLabel,
			termui.Truncate(e.Description, 34))
	}
	termui.Writef(os.Stdout, "\n  %s\n\n", termui.Gray("● = enabled · enable with: amnis ulm add-list <id>"))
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
		if IsHelpFlag(a) {
			return "", "", "", 1, flag.ErrHelp
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			return "", "", "", 1, fmt.Errorf("unknown flag: %s", a)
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

func runULMUpdate(ctx context.Context, args []string, cfg *config.AmnisConfig, mgr *config.Manager, ulmGuard ulm.StreamFetcher, l *logger.Logger, onReload func()) error {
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
	if cat.MigrateBuiltinProviderPaths(mgr, l) && mgr != nil {
		cfg = mgr.Get()
	}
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
	callReload(onReload)
	return renderULMOutput("  " + termui.BadgeOK(fmt.Sprintf("OTA catalog feed checked: %d built-in list(s) updated.", updated)))
}

// RenderULMList prints configured ULM providers and custom entries to stdout.
func RenderULMList(cfg *config.AmnisConfig, customPath string) error {
	return renderULMList(cfg, customPath)
}

func renderULMList(cfg *config.AmnisConfig, customPath string) error {
	termui.Writef(os.Stdout, "\n  %s %s %s\n",
		termui.Gray(termui.PadRight("ID", 18)),
		termui.Gray(termui.PadRight("NAME", 24)),
		termui.Gray("SOURCE"))
	termui.Writeln(os.Stdout, "  "+termui.Gray(strings.Repeat("─", 74)))
	for _, p := range cfg.ULM.Providers {
		termui.Writef(os.Stdout, "  %s %s %s\n",
			termui.Bold(termui.PadRight(p.ID, 18)),
			termui.PadRight(p.Name, 24),
			termui.Gray(termui.Truncate(p.URL, 30)))
	}
	if data, err := os.ReadFile(customPath); err == nil && strings.TrimSpace(string(data)) != "" {
		termui.Writef(os.Stdout, "\n  %s\n%s\n", termui.Gray("Custom entries ("+customPath+"):"), string(data))
	}
	termui.Writeln(os.Stdout)
	return nil
}

func renderULMOutput(msg string) error {
	termui.Writeln(os.Stdout, msg)
	return nil
}

func syncULMProviders(ctx context.Context, cfg *config.AmnisConfig, ulmGuard ulm.StreamFetcher, l *logger.Logger) error {
	if cfg == nil || ulmGuard == nil {
		return nil
	}
	SyncBuiltInLists(ctx, cfg, l)
	coord := NewULMCoordinator(cfg, ulmGuard, l)
	return coord.RefreshAll(ctx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) })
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
	for line := range strings.SplitSeq(string(existing), "\n") {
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
