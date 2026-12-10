// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
)

const (
	maxManifestBytes = 512 * 1024
	maxFeedListBytes = 2 * 1024 * 1024
)

// FeedListEntry describes a single built-in list artifact published in manifest.json.
type FeedListEntry struct {
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Entries int    `json:"entries"`
}

// FeedManifest is the SHA-256 signed/verified catalog manifest for independent OTA list updates.
type FeedManifest struct {
	Version     string                   `json:"version"`
	GeneratedAt string                   `json:"generated_at"`
	Lists       map[string]FeedListEntry `json:"lists"`
}

// BuildManifest constructs a deterministic SHA-256 FeedManifest from the embedded catalog.
func BuildManifest(c *Catalog, version string, now time.Time) (*FeedManifest, error) {
	if c == nil {
		return nil, errors.New("catalog: nil catalog")
	}
	if version == "" {
		version = now.UTC().Format("2006.01.02")
	}
	m := &FeedManifest{
		Version:     version,
		GeneratedAt: now.UTC().Format(time.RFC3339),
		Lists:       make(map[string]FeedListEntry),
	}
	for i := range c.Lists {
		e := &c.Lists[i]
		if e.Kind != KindBuiltin {
			continue
		}
		raw, err := c.ReadBuiltin(e.ID)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(raw)
		m.Lists[e.ID] = FeedListEntry{
			Path:    e.File,
			SHA256:  hex.EncodeToString(sum[:]),
			Entries: countActiveListEntries(string(raw)),
		}
	}
	return m, nil
}

// UpdateFromFeed fetches manifest.json from feedBaseURL via the SSRF-hardened StreamFetcher,
// verifies SHA-256 checksums fail-closed, and atomically updates requested built-in lists on disk.
func (c *Catalog) UpdateFromFeed(
	ctx context.Context,
	fetcher ulm.StreamFetcher,
	feedBaseURL string,
	ids []string,
	dstResolver func(Entry) string,
) (updated int, err error) {
	if fetcher == nil {
		return 0, errors.New("catalog: stream fetcher is required for OTA update")
	}
	base := strings.TrimRight(strings.TrimSpace(feedBaseURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(c.FeedBaseURL), "/")
	}
	if base == "" {
		return 0, errors.New("catalog: OTA feed base URL is empty")
	}

	manifestBytes, err := fetchBounded(ctx, fetcher, base+"/manifest.json", maxManifestBytes)
	if err != nil {
		return 0, fmt.Errorf("catalog: fetch manifest.json: %w", err)
	}
	var manifest FeedManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return 0, fmt.Errorf("catalog: parse manifest.json: %w", err)
	}
	if len(manifest.Lists) == 0 {
		return 0, errors.New("catalog: manifest contains no lists")
	}

	targetIDs := ids
	if len(targetIDs) == 0 {
		for i := range c.Lists {
			if c.Lists[i].Kind == KindBuiltin {
				targetIDs = append(targetIDs, c.Lists[i].ID)
			}
		}
	}

	for _, id := range targetIDs {
		entry, ok := c.ByID(id)
		if !ok || entry.Kind != KindBuiltin {
			continue
		}
		meta, inFeed := manifest.Lists[id]
		if !inFeed || meta.Path == "" || len(meta.SHA256) != 64 {
			return updated, fmt.Errorf("catalog: list %q missing valid manifest metadata", id)
		}
		if !isSafeFeedRelPath(meta.Path) {
			return updated, fmt.Errorf("catalog: unsafe manifest path %q for %s", meta.Path, id)
		}

		listURL := base + "/" + strings.TrimLeft(meta.Path, "/")
		payload, fErr := fetchBounded(ctx, fetcher, listURL, maxFeedListBytes)
		if fErr != nil {
			return updated, fmt.Errorf("catalog: fetch %s: %w", id, fErr)
		}

		sum := sha256.Sum256(payload)
		gotHash := hex.EncodeToString(sum[:])
		if !strings.EqualFold(gotHash, meta.SHA256) {
			return updated, fmt.Errorf("catalog: SHA-256 mismatch for %s (got %s, want %s)", id, gotHash, meta.SHA256)
		}
		if countActiveListEntries(string(payload)) == 0 {
			return updated, fmt.Errorf("catalog: refusing empty OTA list %q", id)
		}
		if issues, cidrs := validateBuiltinContent(&entry, string(payload), make(map[string]string), make(map[string]string)); len(issues) > 0 || cidrs > maxTotalCIDRBudget {
			return updated, fmt.Errorf("catalog: OTA content validation failed for %s: %s", id, strings.Join(issues, "; "))
		}

		dst := entry.ResolvedLocalPath()
		if dstResolver != nil {
			dst = dstResolver(entry)
		}
		changed, wErr := WriteIfChanged(dst, payload)
		if wErr != nil {
			return updated, wErr
		}
		_ = atomicfs.WriteFile(dst+".ota", []byte(gotHash+"\n"), 0o644)
		if changed {
			updated++
		}
	}
	return updated, nil
}

func fetchBounded(ctx context.Context, fetcher ulm.StreamFetcher, rawURL string, limit int64) ([]byte, error) {
	rc, err := fetcher.FetchStream(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()

	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("payload from %s exceeds %d byte limit", rawURL, limit)
	}
	return data, nil
}

func isSafeFeedRelPath(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.ContainsAny(rel, "\\?# \t\r\n") {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func countActiveListEntries(content string) int {
	n := 0
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		n++
	}
	return n
}
