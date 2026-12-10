// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package logger

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogger_ContextAndTraceNoCollision(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	l := NewTUI(false, &buf, nil)

	ctx := WithTrace(context.Background())
	wantTrace := FromTrace(ctx)
	if wantTrace == "" {
		t.Fatal("expected non-empty trace_id")
	}

	// Regression test: ToContext must NOT overwrite trace_id.
	ctx = ToContext(ctx, l)
	if got := FromContext(ctx); got != l {
		t.Fatal("FromContext did not return embedded logger")
	}
	if got := FromTrace(ctx); got != wantTrace {
		t.Fatalf("FromTrace after ToContext = %q, want %q", got, wantTrace)
	}

	l.InfoContext(ctx, "correlated event")
	out := buf.String()
	if !strings.Contains(out, "trace_id="+wantTrace) {
		t.Errorf("expected trace_id=%s in log output, got: %s", wantTrace, out)
	}
}

func TestLogger_SplitSystemAndQueryRouting(t *testing.T) {
	t.Parallel()

	var sysBuf, queryBuf bytes.Buffer
	l := NewTUI(true, &sysBuf, &queryBuf)

	l.WithComponent("core").Info("system boot")
	l.WithComponent(ComponentDNSQuery).Info("dns query", slog.String(KeyDomain, "example.com"))

	if !strings.Contains(sysBuf.String(), "system boot") {
		t.Errorf("system log missing core event: %s", sysBuf.String())
	}
	if strings.Contains(sysBuf.String(), "dns query") {
		t.Errorf("system log should not contain dns-query events: %s", sysBuf.String())
	}
	if !strings.Contains(queryBuf.String(), "dns query") {
		t.Errorf("query log missing dns-query event: %s", queryBuf.String())
	}
	if strings.Contains(queryBuf.String(), "system boot") {
		t.Errorf("query log should not contain system events: %s", queryBuf.String())
	}
}

func TestLogger_UniqueTraceIDs(t *testing.T) {
	t.Parallel()

	seen := make(map[string]struct{}, 64)
	for range 64 {
		id := FromTrace(WithTrace(context.Background()))
		if len(id) != 24 {
			t.Fatalf("unexpected trace_id length %d: %q", len(id), id)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate trace_id generated: %s", id)
		}
		seen[id] = struct{}{}
	}
}

func TestRotatingWriter_RotatesAndHandlesErrorSafely(t *testing.T) {
	t.Parallel()

	logPath := filepath.Join(t.TempDir(), "amnis.log")
	w, err := NewRotatingFile(logPath, 64)
	if err != nil {
		t.Fatalf("NewRotatingFile() error = %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })

	payload := []byte(strings.Repeat("a", 40) + "\n")
	if _, err := w.Write(payload); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if _, err := w.Write(payload); err != nil {
		t.Fatalf("second write (rotation): %v", err)
	}

	if _, err := os.Stat(logPath + ".1"); err != nil {
		t.Errorf("expected rotated backup %s.1: %v", logPath, err)
	}

	// Simulate un-reopenable path on rotation: must return error instead of nil panic.
	badDir := filepath.Join(t.TempDir(), "missing", "amnis.log")
	w.path = badDir
	w.size = w.maxBytes
	if _, err := w.Write([]byte("trigger-rotate-error\n")); err == nil {
		t.Error("expected error when rotation cannot reopen file, got nil")
	}
}

func TestLogger_DiscardAndNilSafety(t *testing.T) {
	t.Parallel()

	var nilLogger *Logger
	if nilLogger.WithComponent("x") == nil {
		t.Fatal("nilLogger.WithComponent returned nil")
	}
	if FromContext(context.Background()) == nil {
		t.Fatal("FromContext on empty ctx returned nil")
	}
	d := NewDiscard()
	d.Info("discarded")
}

func TestLogger_DeduplicatesComponentAttr(t *testing.T) {
	t.Parallel()

	var sysBuf, queryBuf bytes.Buffer
	root := NewTUI(true, &sysBuf, &queryBuf)

	chained := root.WithComponent("core").With(slog.String(KeyTraceID, "abc123")).WithComponent("core").WithComponent("telemetry-hub")
	chained.Info("heartbeat", slog.String(KeyOp, "resource-heartbeat"))

	sysOut := sysBuf.String()
	if got := strings.Count(sysOut, "component="); got != 1 {
		t.Fatalf("expected exactly 1 component attribute, got %d in: %s", got, sysOut)
	}
	if !strings.Contains(sysOut, "component=telemetry-hub") {
		t.Errorf("expected most specific component=telemetry-hub, got: %s", sysOut)
	}
	if !strings.Contains(sysOut, "trace_id=abc123") {
		t.Errorf("expected non-component attrs preserved, got: %s", sysOut)
	}

	// Chained override to dns-query must still route exclusively to queryBuf with a single component key.
	chained.WithComponent(ComponentDNSQuery).Info("snooped", slog.String(KeyDomain, "example.com"))
	if strings.Contains(sysBuf.String(), "snooped") {
		t.Errorf("dns-query event leaked into system log: %s", sysBuf.String())
	}
	qOut := queryBuf.String()
	if got := strings.Count(qOut, "component="); got != 1 || !strings.Contains(qOut, "component=dns-query") {
		t.Errorf("expected single component=dns-query in query log, got: %s", qOut)
	}
}
