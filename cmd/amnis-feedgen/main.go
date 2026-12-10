// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package main exports the embedded ULM 2.0 catalog as a static SHA-256 OTA feed
// (manifest.json + builtin/*/*.list) ready for GitHub Pages publishing at /lists/.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "amnis-feedgen: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("amnis-feedgen", flag.ContinueOnError)
	var outDir, version string
	fs.StringVar(&outDir, "out", "_site/lists", "Output directory for manifest.json and builtin lists")
	fs.StringVar(&version, "version", "", "Manifest version string (default: UTC YYYY.MM.DD)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cat, err := catalog.Load()
	if err != nil {
		return fmt.Errorf("load embedded catalog: %w", err)
	}
	if issues := catalog.ValidateCatalog(cat); len(issues) > 0 {
		return fmt.Errorf("catalog lint failed (%d issues): %s", len(issues), issues[0])
	}

	manifest, err := catalog.BuildManifest(cat, version, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("build manifest: %w", err)
	}
	if err = os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	for i := range cat.Lists {
		entry := &cat.Lists[i]
		if entry.Kind != catalog.KindBuiltin {
			continue
		}
		raw, rErr := cat.ReadBuiltin(entry.ID)
		if rErr != nil {
			return fmt.Errorf("read builtin %s: %w", entry.ID, rErr)
		}
		dst := filepath.Join(outDir, filepath.FromSlash(entry.File))
		if mkErr := os.MkdirAll(filepath.Dir(dst), 0o755); mkErr != nil {
			return fmt.Errorf("mkdir %s: %w", dst, mkErr)
		}
		if wErr := os.WriteFile(dst, raw, 0o644); wErr != nil {
			return fmt.Errorf("write %s: %w", dst, wErr)
		}
	}

	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal manifest: %w", err)
	}
	manifestJSON = append(manifestJSON, '\n')
	if wErr := os.WriteFile(filepath.Join(outDir, "manifest.json"), manifestJSON, 0o644); wErr != nil {
		return fmt.Errorf("write manifest.json: %w", wErr)
	}
	_, _ = fmt.Fprintf(os.Stdout, "Exported ULM OTA feed (%d lists, version %s) -> %s\n", len(manifest.Lists), manifest.Version, outDir)
	return nil
}
