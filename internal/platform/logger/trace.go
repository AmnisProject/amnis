// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package logger provides structured logfmt logging and correlation tracing for Amnis.
package logger

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"time"
)

// WithTrace returns a new context carrying a time-ordered cryptographically unique trace_id.
// Format: 48-bit millisecond timestamp (12 hex chars) + 48-bit random suffix (12 hex chars).
func WithTrace(ctx context.Context) context.Context {
	var raw [12]byte
	ms := uint64(time.Now().UnixMilli())
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], ms)
	copy(raw[:6], ts[2:8])
	_, _ = rand.Read(raw[6:])
	return context.WithValue(ctx, traceCtxKey{}, hex.EncodeToString(raw[:]))
}

// FromTrace extracts the trace_id from ctx, or returns an empty string if absent.
func FromTrace(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if id, ok := ctx.Value(traceCtxKey{}).(string); ok {
		return id
	}
	return ""
}
