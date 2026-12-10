// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type stubStreamFetcher struct {
	files map[string][]byte
}

func (s *stubStreamFetcher) FetchStream(_ context.Context, rawURL string) (io.ReadCloser, error) {
	data, ok := s.files[rawURL]
	if !ok {
		return nil, fmt.Errorf("404 not found: %s", rawURL)
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

// TestCatalogLint enforces syntax, duplicate, CIDR, TLD, and bypass-conflict invariants
// across lists/catalog.yaml and every embedded built-in list (invoked by `task lists:lint`).
func TestCatalogLint(t *testing.T) {
	t.Parallel()
	cat, err := Load()
	if err != nil {
		t.Fatalf("Load embedded catalog failed: %v", err)
	}
	if len(cat.All()) == 0 {
		t.Fatal("catalog has zero lists")
	}
	if issues := ValidateCatalog(cat); len(issues) > 0 {
		t.Fatalf("catalog lint found %d issue(s):\n- %s", len(issues), strings.Join(issues, "\n- "))
	}

	// Verify key defaults: RU bypass enabled with route_id=0, Gaming disabled by default.
	bypass, ok := cat.ByID("amnis-ru-bypass")
	if !ok || !bypass.DefaultEnabled || bypass.RouteID != 0 {
		t.Fatalf("amnis-ru-bypass misconfigured: %+v (ok=%v)", bypass, ok)
	}
	gaming, ok := cat.ByID("amnis-gaming")
	if !ok || gaming.DefaultEnabled {
		t.Fatalf("amnis-gaming must exist and be disabled by default: %+v (ok=%v)", gaming, ok)
	}
}

func TestValidateCatalog_DetectsViolations(t *testing.T) {
	t.Parallel()
	unlock := map[string]string{}
	bypass := map[string]string{}

	issues, cidrs := validateBuiltinContent(
		&Entry{ID: "bad", File: "bad.list", RouteID: 1},
		"example.com\nexample.com\ncom\n192.168.1.0/24\n149.154.160.0/20\n",
		unlock,
		bypass,
	)
	if cidrs != 1 {
		t.Errorf("expected 1 valid public CIDR, got %d", cidrs)
	}
	if len(issues) != 3 {
		t.Fatalf("expected 3 lint issues (dup, bare TLD, RFC1918 CIDR), got %d: %v", len(issues), issues)
	}
}

func TestUpdateFromFeed_SHA256FailClosedAndSuccess(t *testing.T) {
	t.Parallel()
	cat := MustLoad()
	dir := t.TempDir()
	dstFor := func(e Entry) string { return filepath.Join(dir, e.ID+".list") }

	// Seed initial embedded copy on disk.
	if err := cat.SyncBuiltin(context.Background(), "amnis-x", dstFor(Entry{ID: "amnis-x"})); err != nil {
		t.Fatalf("seed SyncBuiltin: %v", err)
	}
	origBytes, err := os.ReadFile(filepath.Join(dir, "amnis-x.list"))
	if err != nil {
		t.Fatalf("read seeded file: %v", err)
	}

	baseURL := "https://lists.example.test/lists"
	newPayload := []byte("# Updated X list\nx.com\ntwitter.com\ngrok.com\n")
	sum := sha256.Sum256(newPayload)
	goodHash := hex.EncodeToString(sum[:])

	// 1. Tampered SHA-256 must fail closed and leave the on-disk file intact.
	badManifest, _ := json.Marshal(FeedManifest{
		Version: "2026.12.01",
		Lists: map[string]FeedListEntry{
			"amnis-x": {Path: "builtin/social/amnis-x.list", SHA256: strings.Repeat("0", 64), Entries: 3},
		},
	})
	badFetcher := &stubStreamFetcher{files: map[string][]byte{
		baseURL + "/manifest.json":               badManifest,
		baseURL + "/builtin/social/amnis-x.list": newPayload,
	}}
	if _, badErr := cat.UpdateFromFeed(context.Background(), badFetcher, baseURL, []string{"amnis-x"}, dstFor); badErr == nil {
		t.Fatal("expected SHA-256 mismatch error")
	}
	afterBad, _ := os.ReadFile(filepath.Join(dir, "amnis-x.list"))
	if !bytes.Equal(afterBad, origBytes) {
		t.Fatal("failed SHA-256 update modified existing list on disk")
	}

	// 2. Valid SHA-256 updates file atomically and writes .ota marker.
	goodManifest, _ := json.Marshal(FeedManifest{
		Version: "2026.12.01",
		Lists: map[string]FeedListEntry{
			"amnis-x": {Path: "builtin/social/amnis-x.list", SHA256: goodHash, Entries: 3},
		},
	})
	goodFetcher := &stubStreamFetcher{files: map[string][]byte{
		baseURL + "/manifest.json":               goodManifest,
		baseURL + "/builtin/social/amnis-x.list": newPayload,
	}}
	updated, err := cat.UpdateFromFeed(context.Background(), goodFetcher, baseURL, []string{"amnis-x"}, dstFor)
	if err != nil {
		t.Fatalf("valid UpdateFromFeed failed: %v", err)
	}
	if updated != 1 {
		t.Fatalf("expected 1 updated list, got %d", updated)
	}
	afterGood, _ := os.ReadFile(filepath.Join(dir, "amnis-x.list"))
	if !bytes.Equal(afterGood, newPayload) {
		t.Fatalf("updated file mismatch: got %q", string(afterGood))
	}
	if _, err := os.Stat(filepath.Join(dir, "amnis-x.list.ota")); err != nil {
		t.Fatalf("expected .ota marker file, got %v", err)
	}
}

func TestBuildManifest(t *testing.T) {
	t.Parallel()
	cat := MustLoad()
	m, err := BuildManifest(cat, "2026.12.01", time.Date(2026, 12, 1, 19, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("BuildManifest failed: %v", err)
	}
	if len(m.Lists) < 10 {
		t.Fatalf("expected >= 10 built-in lists in manifest, got %d", len(m.Lists))
	}
	if m.Lists["amnis-telegram"].Entries < 30 || len(m.Lists["amnis-telegram"].SHA256) != 64 {
		t.Fatalf("unexpected amnis-telegram manifest entry: %+v", m.Lists["amnis-telegram"])
	}
}
