// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package logger

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

// DefaultMaxLogBytes limits each log file to 2 MB (max 4 MB with .1 backup) on router storage.
const DefaultMaxLogBytes int64 = 2 * 1024 * 1024

// RotatingWriter is a thread-safe size-bounded file writer that rotates <path> to <path>.1.
type RotatingWriter struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	size     int64
	file     *os.File
}

// NewRotatingFile opens or creates a size-bounded rotating log file.
func NewRotatingFile(path string, maxBytes int64) (*RotatingWriter, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxLogBytes
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("logger: mkdir %s: %w", filepath.Dir(path), err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("logger: open log %s: %w", path, err)
	}
	_ = f.Chmod(0o600)
	var curSize int64
	if info, statErr := f.Stat(); statErr == nil {
		curSize = info.Size()
	}
	return &RotatingWriter{
		path:     path,
		maxBytes: maxBytes,
		size:     curSize,
		file:     f,
	}, nil
}

// Write appends p to the log file, rotating to .1 if maxBytes would be exceeded.
func (w *RotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file == nil {
		return 0, os.ErrClosed
	}

	if w.size+int64(len(p)) > w.maxBytes {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}

	if w.file == nil {
		return 0, os.ErrClosed
	}

	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

// Close closes the underlying file.
func (w *RotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

func (w *RotatingWriter) rotateLocked() error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
	_ = os.Rename(w.path, w.path+".1")
	_ = os.Chmod(w.path+".1", 0o600)
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("logger: reopen rotated log %s: %w", w.path, err)
	}
	_ = f.Chmod(0o600)
	w.file = f
	w.size = 0
	return nil
}

// compFilterHandler routes records based on whether component is the DNS query logger
// and deduplicates chained component attributes so each log line emits at most one component key.
type compFilterHandler struct {
	inner     slog.Handler
	onlyQuery bool
	isQuery   bool
	component string
}

func newCompFilterHandler(inner slog.Handler, onlyQuery bool) *compFilterHandler {
	return &compFilterHandler{inner: inner, onlyQuery: onlyQuery}
}

func (h *compFilterHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

//nolint:gocritic // hugeParam: slog.Handler interface mandates slog.Record by value
func (h *compFilterHandler) Handle(ctx context.Context, r slog.Record) error {
	isQ := h.isQuery
	hasRecordComp := false
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == KeyComponent {
			hasRecordComp = true
			isQ = a.Value.String() == ComponentDNSQuery
			return false
		}
		return true
	})
	if h.onlyQuery != isQ {
		return nil
	}
	if !hasRecordComp && h.component != "" {
		r = r.Clone()
		r.AddAttrs(slog.String(KeyComponent, h.component))
	}
	return h.inner.Handle(ctx, r)
}

func (h *compFilterHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	isQ := h.isQuery
	comp := h.component
	filtered := make([]slog.Attr, 0, len(attrs))
	for _, a := range attrs {
		if a.Key == KeyComponent {
			comp = a.Value.String()
			isQ = comp == ComponentDNSQuery
			continue
		}
		filtered = append(filtered, a)
	}
	inner := h.inner
	if len(filtered) > 0 {
		inner = h.inner.WithAttrs(filtered)
	}
	return &compFilterHandler{
		inner:     inner,
		onlyQuery: h.onlyQuery,
		isQuery:   isQ,
		component: comp,
	}
}

func (h *compFilterHandler) WithGroup(name string) slog.Handler {
	return &compFilterHandler{
		inner:     h.inner.WithGroup(name),
		onlyQuery: h.onlyQuery,
		isQuery:   h.isQuery,
		component: h.component,
	}
}
