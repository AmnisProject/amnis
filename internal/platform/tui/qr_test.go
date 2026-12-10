// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"strings"
	"testing"
)

func TestRenderQR_ProducesCompactHighContrastMatrix(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")

	out, err := RenderQR("http://192.168.1.1:9780/?setup=abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG")
	if err != nil {
		t.Fatalf("RenderQR() error = %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) < 15 || len(lines) > 25 {
		t.Fatalf("expected compact QR height (15..25 rows), got %d rows", len(lines))
	}
	if !strings.Contains(out, "\033[30;47m") || !strings.Contains(out, "\033[0m") {
		t.Fatal("expected black-on-white ANSI contrast markers in QR output")
	}
	if !strings.ContainsAny(out, "█▀▄") {
		t.Fatal("expected UTF-8 half-block QR glyphs")
	}
}

func TestRenderQR_RespectsNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")

	out, err := RenderQR("http://192.168.1.1:9780/")
	if err != nil {
		t.Fatalf("RenderQR() error = %v", err)
	}
	if strings.Contains(out, "\033[") {
		t.Fatal("expected zero ANSI escape codes when NO_COLOR is set")
	}
	if !strings.ContainsAny(out, "█▀▄") {
		t.Fatal("expected UTF-8 half-block QR glyphs even with NO_COLOR")
	}
}
