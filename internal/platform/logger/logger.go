// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package logger

import (
	"context"
	"io"
	"log/slog"
	"os"
)

// Logger is a thin wrapper around slog.Logger providing component tagging
// and logfmt-only multi-sink routing (system log vs DNS query log).
type Logger struct {
	*slog.Logger
}

// New creates a root logfmt logger writing to stdout and an optional system file.
func New(debug bool, file io.Writer) *Logger {
	return newLogger(debug, true, file, nil)
}

// NewWithQueryFile creates a root logger that routes operational logs to sysFile
// and high-frequency DNS snooping logs (component=dns-query) to queryFile.
func NewWithQueryFile(debug bool, sysFile, queryFile io.Writer) *Logger {
	return newLogger(debug, true, sysFile, queryFile)
}

// NewTUI creates a root logger for interactive ANSI CLI sessions (writes to files only, never stdout).
func NewTUI(debug bool, sysFile, queryFile io.Writer) *Logger {
	return newLogger(debug, false, sysFile, queryFile)
}

func newLogger(debug, consoleStdout bool, sysFile, queryFile io.Writer) *Logger {
	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}

	opts := &slog.HandlerOptions{
		Level: level,
	}

	handlers := make([]slog.Handler, 0, 3)
	if consoleStdout {
		handlers = append(handlers, newCompFilterHandler(slog.NewTextHandler(os.Stdout, opts), false))
	}
	if sysFile != nil {
		handlers = append(handlers, newCompFilterHandler(slog.NewTextHandler(sysFile, opts), false))
	}
	if queryFile != nil {
		handlers = append(handlers, newCompFilterHandler(slog.NewTextHandler(queryFile, opts), true))
	}

	l := slog.New(&multiHandler{handlers: handlers})
	slog.SetDefault(l)

	return &Logger{Logger: l}
}

// WithComponent returns a child logger tagged with a specific component name.
func (l *Logger) WithComponent(name string) *Logger {
	if l == nil || l.Logger == nil {
		return Default().WithComponent(name)
	}
	return l.With(slog.String(KeyComponent, name))
}

// With returns a child logger with the given slog attributes.
func (l *Logger) With(args ...any) *Logger {
	if l == nil || l.Logger == nil {
		return Default().With(args...)
	}
	return &Logger{Logger: l.Logger.With(args...)}
}

// Default returns a fallback logger wrapping slog.Default().
func Default() *Logger {
	return &Logger{Logger: slog.Default()}
}

// NewDiscard creates a silent logfmt logger for unit tests.
func NewDiscard() *Logger {
	return &Logger{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// --- Internal Multi-Sink Handler ---

type multiHandler struct {
	handlers []slog.Handler
}

func (m *multiHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, h := range m.handlers {
		if h.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

// Handle clones the record when adding trace_id and broadcasts it to all enabled handlers.
//
//nolint:gocritic // hugeParam: slog.Handler interface mandates slog.Record by value
func (m *multiHandler) Handle(ctx context.Context, r slog.Record) error {
	if traceID := FromTrace(ctx); traceID != "" {
		r = r.Clone()
		r.AddAttrs(slog.String(KeyTraceID, traceID))
	}

	for _, h := range m.handlers {
		if h.Enabled(ctx, r.Level) {
			_ = h.Handle(ctx, r)
		}
	}
	return nil
}

func (m *multiHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	newHandlers := make([]slog.Handler, len(m.handlers))
	for i, h := range m.handlers {
		newHandlers[i] = h.WithAttrs(attrs)
	}
	return &multiHandler{handlers: newHandlers}
}

func (m *multiHandler) WithGroup(name string) slog.Handler {
	newHandlers := make([]slog.Handler, len(m.handlers))
	for i, h := range m.handlers {
		newHandlers[i] = h.WithGroup(name)
	}
	return &multiHandler{handlers: newHandlers}
}

// Distinct unexported context key types prevent key collisions in context.WithValue.
type (
	loggerCtxKey struct{}
	traceCtxKey  struct{}
)

// FromContext retrieves a logger from ctx or returns Default().
func FromContext(ctx context.Context) *Logger {
	if ctx != nil {
		if l, ok := ctx.Value(loggerCtxKey{}).(*Logger); ok && l != nil {
			return l
		}
	}
	return Default()
}

// ToContext embeds a logger into ctx without colliding with trace_id.
func ToContext(ctx context.Context, l *Logger) context.Context {
	return context.WithValue(ctx, loggerCtxKey{}, l)
}
