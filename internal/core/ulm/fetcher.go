// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"
)

const (
	// DefaultMaxFetchSize is the safety limit for a single list (20MB).
	// Most blocklists are 1-5MB. 20MB is a safe upper bound for 128MB RAM devices.
	DefaultMaxFetchSize = 20 * 1024 * 1024
	// DefaultFetchTimeout is the maximum time allowed for a single fetch operation.
	DefaultFetchTimeout = 60 * time.Second
)

// StreamFetcher defines the interface for secure data streaming.
// Implemented by platform/network.AstGuard.
type StreamFetcher interface {
	FetchStream(ctx context.Context, source string) (io.ReadCloser, error)
}

// Fetcher implements the domain list acquisition logic via secure transport.
type Fetcher struct {
	guard  StreamFetcher
	logger *slog.Logger
}

// NewFetcher initializes a new ULM fetcher using the provided secure guard.
func NewFetcher(guard StreamFetcher, logger *slog.Logger) *Fetcher {
	if logger == nil {
		logger = slog.Default()
	}

	return &Fetcher{
		guard:  guard,
		logger: logger.With(slog.String("component", "ulm-fetcher")),
	}
}

// Fetch acquires data from a remote URL or local path via AST Guard.
func (f *Fetcher) Fetch(ctx context.Context, p *Provider) (io.ReadCloser, error) {
	f.logger.Debug("initiating secure fetch",
		slog.String("name", p.Name),
		slog.String("url", p.URL))

	// AST Guard handles domain validation, HTTPS enforcement, and stream creation.
	stream, err := f.guard.FetchStream(ctx, p.URL)
	if err != nil {
		return nil, fmt.Errorf("ulm: secure fetch failed: %w", err)
	}

	// Safety: Enforce strict DefaultMaxFetchSize error (not silent truncation) to prevent OOM on MIPS.
	return &fetchReadCloser{
		reader:    stream,
		closer:    stream,
		remaining: DefaultMaxFetchSize,
	}, nil
}

// fetchReadCloser enforces a hard byte limit and ensures the underlying stream is closed.
type fetchReadCloser struct {
	reader    io.Reader
	closer    io.Closer
	remaining int64
}

func (f *fetchReadCloser) Read(p []byte) (n int, err error) {
	if f.remaining <= 0 {
		var probe [1]byte
		pn, perr := f.reader.Read(probe[:])
		if pn > 0 {
			return 0, fmt.Errorf("ulm: list exceeds %d byte safety limit", DefaultMaxFetchSize)
		}
		if perr != nil {
			return 0, perr
		}
		return 0, io.EOF
	}
	if int64(len(p)) > f.remaining {
		p = p[:f.remaining]
	}
	n, err = f.reader.Read(p)
	f.remaining -= int64(n)
	return n, err
}

func (f *fetchReadCloser) Close() error {
	return f.closer.Close()
}
