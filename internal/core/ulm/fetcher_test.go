// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"context"
	"io"
	"strings"
	"testing"
)

type mockStreamFetcher struct {
	fn func(source string) (io.ReadCloser, error)
}

func (m *mockStreamFetcher) FetchStream(_ context.Context, source string) (io.ReadCloser, error) {
	return m.fn(source)
}

func TestFetcher_Industrial(t *testing.T) {
	ctx := context.Background()

	t.Run("Successful Fetch", func(t *testing.T) {
		content := "domain1.com\ndomain2.com"
		mock := &mockStreamFetcher{
			fn: func(source string) (io.ReadCloser, error) {
				return io.NopCloser(strings.NewReader(content)), nil
			},
		}

		fetcher := NewFetcher(mock, nil)
		p := &Provider{URL: "https://example.com/list.txt"}

		rc, err := fetcher.Fetch(ctx, p)
		if err != nil {
			t.Fatalf("fetch failed: %v", err)
		}

		data, _ := io.ReadAll(rc)
		_ = rc.Close()

		if string(data) != content {
			t.Errorf("expected %q, got %q", content, string(data))
		}
	})

	t.Run("Fetch Error Handling", func(t *testing.T) {
		mock := &mockStreamFetcher{
			fn: func(source string) (io.ReadCloser, error) {
				return nil, io.ErrUnexpectedEOF
			},
		}

		fetcher := NewFetcher(mock, nil)
		p := &Provider{URL: "https://example.com/bad"}

		_, err := fetcher.Fetch(ctx, p)
		if err == nil {
			t.Error("expected error, got nil")
		}
	})
}
