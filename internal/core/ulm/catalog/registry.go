// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package catalog provides the single-source-of-truth registry, linter,
// disk synchronization, and SHA-256 OTA feed support for Amnis unlock/bypass lists.
package catalog

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/lists"
)

// Kind identifies how a catalog list is provisioned and refreshed.
type Kind string

// Built-in, external, and local catalog list kinds.
const (
	KindBuiltin  Kind = "builtin"
	KindExternal Kind = "external"
	KindLocal    Kind = "local"
)

// Entry describes a single unlock or bypass list in lists/catalog.yaml.
type Entry struct {
	ID             string `yaml:"id" json:"id"`
	Name           string `yaml:"name" json:"name"`
	Category       string `yaml:"category" json:"category"`
	Kind           Kind   `yaml:"kind" json:"kind"`
	Description    string `yaml:"description" json:"description"`
	DefaultEnabled bool   `yaml:"default_enabled" json:"default_enabled"`
	RouteID        uint32 `yaml:"route_id" json:"route_id"`
	HasCIDR        bool   `yaml:"has_cidr" json:"has_cidr"`
	File           string `yaml:"file,omitempty" json:"file,omitempty"`
	LocalPath      string `yaml:"local_path,omitempty" json:"local_path,omitempty"`
	URL            string `yaml:"url,omitempty" json:"url,omitempty"`
}

// ResolvedLocalPath maps the catalog entry's filename into the active platform's ConfigDir
// (`/opt/etc/amnis/<file>` on Keenetic Entware, `/etc/amnis/<file>` on OpenWrt).
func (e *Entry) ResolvedLocalPath() string {
	if e.LocalPath == "" {
		return ""
	}
	return platform.DefaultPaths().ListFile(filepath.Base(e.LocalPath))
}

// EffectiveSource returns the ULM provider URL (platform-resolved local disk path for
// built-in/local lists, HTTPS URL for external community lists).
func (e *Entry) EffectiveSource() string {
	if resolved := e.ResolvedLocalPath(); resolved != "" {
		return resolved
	}
	return e.URL
}

// Catalog holds the parsed lists/catalog.yaml manifest and lookup indexes.
type Catalog struct {
	Version     int     `yaml:"version"`
	FeedBaseURL string  `yaml:"feed_base_url"`
	Lists       []Entry `yaml:"lists"`

	byID        map[string]Entry
	byLocalPath map[string]Entry
}

var (
	defaultOnce   sync.Once
	defaultCat    *Catalog
	errDefaultCat error
)

// Load parses and caches the embedded lists/catalog.yaml manifest.
func Load() (*Catalog, error) {
	defaultOnce.Do(func() {
		raw, err := lists.FS.ReadFile("catalog.yaml")
		if err != nil {
			errDefaultCat = fmt.Errorf("catalog: read embedded catalog.yaml: %w", err)
			return
		}
		var cat Catalog
		if err := yaml.Unmarshal(raw, &cat); err != nil {
			errDefaultCat = fmt.Errorf("catalog: parse catalog.yaml: %w", err)
			return
		}
		cat.byID = make(map[string]Entry, len(cat.Lists))
		cat.byLocalPath = make(map[string]Entry, len(cat.Lists))
		for i := range cat.Lists {
			e := cat.Lists[i]
			cat.byID[e.ID] = e
			if e.LocalPath != "" {
				cat.byLocalPath[e.LocalPath] = e
			}
		}
		defaultCat = &cat
	})
	return defaultCat, errDefaultCat
}

// MustLoad returns the embedded catalog or panics on broken build assets.
func MustLoad() *Catalog {
	cat, err := Load()
	if err != nil {
		panic(err)
	}
	return cat
}

// All returns a copy of all catalog entries in display order.
func (c *Catalog) All() []Entry {
	out := make([]Entry, len(c.Lists))
	copy(out, c.Lists)
	return out
}

// ByID looks up an entry by its canonical ID.
func (c *Catalog) ByID(id string) (Entry, bool) {
	e, ok := c.byID[strings.TrimSpace(id)]
	return e, ok
}

// ByLocalPath looks up an entry by its canonical, active-platform, or legacy `/lists/` on-disk path.
func (c *Catalog) ByLocalPath(path string) (Entry, bool) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return Entry{}, false
	}
	if e, ok := c.byLocalPath[trimmed]; ok {
		return e, true
	}
	base := filepath.Base(trimmed)
	dir := filepath.Clean(filepath.Dir(trimmed))
	isLegacyListsDir := filepath.Base(dir) == "lists"
	for i := range c.Lists {
		if c.Lists[i].LocalPath == "" {
			continue
		}
		if c.Lists[i].ResolvedLocalPath() == trimmed {
			return c.Lists[i], true
		}
		if isLegacyListsDir && filepath.Base(c.Lists[i].LocalPath) == base {
			return c.Lists[i], true
		}
	}
	return Entry{}, false
}

// DefaultEnabledIDs returns a map of all entries enabled by default on fresh setup.
func (c *Catalog) DefaultEnabledIDs() map[string]bool {
	out := make(map[string]bool)
	for i := range c.Lists {
		if c.Lists[i].DefaultEnabled {
			out[c.Lists[i].ID] = true
		}
	}
	return out
}

// ReadBuiltin returns the raw embedded bytes of a built-in list by ID.
func (c *Catalog) ReadBuiltin(id string) ([]byte, error) {
	e, ok := c.ByID(id)
	if !ok {
		return nil, fmt.Errorf("catalog: unknown list %q", id)
	}
	if e.Kind != KindBuiltin || e.File == "" {
		return nil, fmt.Errorf("catalog: list %q is not a built-in embedded list", id)
	}
	data, err := lists.FS.ReadFile(e.File)
	if err != nil {
		return nil, fmt.Errorf("catalog: read embedded %s: %w", e.File, err)
	}
	return data, nil
}
