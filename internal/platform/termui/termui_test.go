// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package termui

import (
	"strings"
	"testing"
)

func TestANSIHelpers(t *testing.T) {
	t.Parallel()

	if got := PadRight("abc", 6); got != "abc   " {
		t.Fatalf("PadRight = %q, want %q", got, "abc   ")
	}
	if got := Truncate("abcdefghij", 6); got != "abcde…" && got != "abc..." {
		t.Fatalf("Truncate = %q, want truncated 6-char string", got)
	}
	if got := Banner("AMNIS", "Test"); !strings.Contains(got, "AMNIS") || !strings.Contains(got, "Test") {
		t.Fatalf("Banner missing content: %q", got)
	}
	if got := KV("Mode", "active"); !strings.Contains(got, "Mode:") || !strings.Contains(got, "active") {
		t.Fatalf("KV missing content: %q", got)
	}
	if got := BadgeOK("ready"); !strings.Contains(got, "ready") {
		t.Fatalf("BadgeOK missing content: %q", got)
	}
}

func TestTerminalInputHelpers(t *testing.T) {
	t.Parallel()

	if got := StripBracketPaste("\x1b[200~hello world\x1b[201~\r\n"); got != "hello world" {
		t.Fatalf("StripBracketPaste = %q, want %q", got, "hello world")
	}
	line, err := ReadLineUnbuffered(strings.NewReader("first line\r\nsecond"))
	if err != nil || line != "first line" {
		t.Fatalf("ReadLineUnbuffered = (%q, %v), want (%q, nil)", line, err, "first line")
	}
}

func TestRenderQR(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")

	qr, err := RenderQR("http://192.168.1.1:8080/?setup=test")
	if err != nil {
		t.Fatalf("RenderQR failed: %v", err)
	}
	if !strings.Contains(qr, "\033[30;47m") || !strings.Contains(qr, "\033[0m") {
		t.Fatalf("expected inverted ANSI blocks in QR output")
	}
}
