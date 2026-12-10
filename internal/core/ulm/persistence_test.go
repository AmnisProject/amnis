// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
)

func TestCacheManager_Industrial(t *testing.T) {
	tempDir := t.TempDir()
	cm := NewCacheManager(tempDir, nil)

	t.Run("Full Cycle with Tee", func(t *testing.T) {
		p := &Provider{ID: "test-id"}
		content := "example.com\ngoogle.com"
		source := io.NopCloser(strings.NewReader(content))

		// 1. Setup Tee
		wrapped, commit := cm.SaveWithTee(context.Background(), p, source)

		// 2. Consume reader (mimics normal processing)
		data, err := io.ReadAll(wrapped)
		if err != nil {
			t.Fatalf("ReadAll failed: %v", err)
		}
		_ = wrapped.Close()

		if string(data) != content {
			t.Errorf("expected content %q, got %q", content, string(data))
		}

		// 3. Commit (rename tmp to bin)
		if cerr := commit(); cerr != nil {
			t.Fatalf("commit failed: %v", cerr)
		}

		// 4. Verify file exists and matches
		path := cm.GetCachePath(p)
		onDisk, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed to read cache file: %v", err)
		}

		if string(onDisk) != content {
			t.Errorf("file on disk %q doesn't match content %q", string(onDisk), content)
		}
	})

	t.Run("Open Non-Existent Cache", func(t *testing.T) {
		p := &Provider{ID: "missing"}
		_, err := cm.OpenCache(p)
		if err == nil {
			t.Error("expected error opening missing cache, got nil")
		}
	})

	t.Run("Ensure Directory Creation", func(t *testing.T) {
		nestedDir := t.TempDir() + "/a/b/c"
		cm2 := NewCacheManager(nestedDir, nil)
		err := cm2.EnsureDir()
		if err != nil {
			t.Fatalf("EnsureDir failed: %v", err)
		}
		if _, err := os.Stat(nestedDir); os.IsNotExist(err) {
			t.Error("directory was not created")
		}
	})
}
