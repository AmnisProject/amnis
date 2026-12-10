// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package termui provides zero-dependency ANSI terminal formatting, UTF-8 QR rendering,
// and TTY password input shared across all Amnis router targets (Keenetic and OpenWrt).
package termui

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Writef writes formatted output to w, ignoring best-effort terminal write errors.
func Writef(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, format, a...)
}

// Writeln writes a line to w, ignoring best-effort terminal write errors.
func Writeln(w io.Writer, a ...any) {
	_, _ = fmt.Fprintln(w, a...)
}

const (
	ansiReset   = "\033[0m"
	ansiBold    = "\033[1m"
	ansiAmber   = "\033[38;5;215m" // Amnezia Golden Apricot (#ffaf5f)
	ansiTeal    = "\033[38;5;43m"  // Amnis River Teal (#00d7af)
	ansiGreen   = "\033[38;5;78m"  // Tunnel OK emerald (#5fd787)
	ansiRed     = "\033[38;5;203m" // Error coral red (#ff5f5f)
	ansiGray    = "\033[38;5;245m" // Muted neutral gray
	ansiClearSc = "\033[H\033[2J"

	maxBannerInner = 76 // 76 + 2 borders = 78 cols (safe for 80-col SSH terminals)
)

func isStdoutTTY() bool {
	fi, err := os.Stdout.Stat()
	return err == nil && (fi.Mode()&os.ModeCharDevice) != 0
}

func colorsEnabled() bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" || os.Getenv("CLICOLOR") == "0" {
		return false
	}
	if os.Getenv("FORCE_COLOR") != "" || os.Getenv("CLICOLOR_FORCE") != "" {
		return true
	}
	return isStdoutTTY()
}

func unicodeEnabled() bool {
	if os.Getenv("AMNIS_ASCII") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	lc := os.Getenv("LC_ALL")
	if lc == "" {
		lc = os.Getenv("LANG")
	}
	return lc != "C" && lc != "POSIX"
}

func styleWrap(code, s string) string {
	if s == "" || !colorsEnabled() {
		return s
	}
	return code + s + ansiReset
}

// Amber styles text in the Amnezia Amber brand accent.
func Amber(s string) string { return styleWrap(ansiAmber, s) }

// BoldAmber styles text in bold Amnezia Amber.
func BoldAmber(s string) string { return styleWrap(ansiBold+ansiAmber, s) }

// Cyan styles text in the Amnis River Teal accent.
func Cyan(s string) string { return styleWrap(ansiTeal, s) }

// BoldCyan styles text in bold River Teal.
func BoldCyan(s string) string { return styleWrap(ansiBold+ansiTeal, s) }

// Green styles text in emerald OK green.
func Green(s string) string { return styleWrap(ansiGreen, s) }

// BoldGreen styles text in bold emerald green.
func BoldGreen(s string) string { return styleWrap(ansiBold+ansiGreen, s) }

// Orange styles text in amber warning color.
func Orange(s string) string { return styleWrap(ansiAmber, s) }

// Red styles text in coral red.
func Red(s string) string { return styleWrap(ansiRed, s) }

// Gray styles text in muted neutral gray.
func Gray(s string) string { return styleWrap(ansiGray, s) }

// Bold styles text in terminal-native bold.
func Bold(s string) string { return styleWrap(ansiBold, s) }

// ClearScreen returns the ANSI clear sequence when interactive colors are enabled.
func ClearScreen() string {
	if !colorsEnabled() {
		return ""
	}
	return ansiClearSc
}

// Truncate clamps s to maxRunes visual characters with an ellipsis when needed.
func Truncate(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return string(r[:maxRunes])
	}
	if unicodeEnabled() {
		return string(r[:maxRunes-1]) + "…"
	}
	if maxRunes <= 3 {
		return string(r[:maxRunes])
	}
	return string(r[:maxRunes-3]) + "..."
}

// PadRight pads plain text s on the right to width runes BEFORE ANSI wrapping.
func PadRight(s string, width int) string {
	s = Truncate(s, width)
	pad := width - len([]rune(s))
	if pad <= 0 {
		return s
	}
	return s + strings.Repeat(" ", pad)
}

// Banner renders a top-level rounded header box clamped to 78 columns.
func Banner(title, subtitle string) string {
	sep := " · "
	tl, tr, bl, br, hz, vt := "╭", "╮", "╰", "╯", "─", "│"
	if !unicodeEnabled() {
		sep = " - "
		tl, tr, bl, br, hz, vt = "+", "+", "+", "+", "-", "|"
	}

	prefixLen := 2 + len([]rune(title)) + len([]rune(sep))
	maxSub := maxBannerInner - prefixLen - 2
	if maxSub < 8 {
		maxSub = 8
	}
	sub := Truncate(subtitle, maxSub)

	contentPlain := fmt.Sprintf("  %s%s%s", title, sep, sub)
	innerWidth := 68
	if w := len([]rune(contentPlain)) + 2; w > innerWidth {
		innerWidth = w
	}
	if innerWidth > maxBannerInner {
		innerWidth = maxBannerInner
	}

	top := tl + strings.Repeat(hz, innerWidth) + tr
	bot := bl + strings.Repeat(hz, innerWidth) + br
	pad := innerWidth - len([]rune(contentPlain))
	if pad < 0 {
		pad = 0
	}
	mid := Gray(vt) + BoldAmber("  "+title) + Gray(sep+sub) + strings.Repeat(" ", pad) + Gray(vt)
	return Gray(top) + "\n" + mid + "\n" + Gray(bot)
}

// Section renders a horizontal section divider with a title.
func Section(step, title string) string {
	hz := "─"
	if !unicodeEnabled() {
		hz = "-"
	}
	label := fmt.Sprintf(" %s %s ", step, title)
	if step == "" {
		label = fmt.Sprintf(" %s ", title)
	}
	lineLen := 70 - len([]rune(label))
	if lineLen < 4 {
		lineLen = 4
	}
	lead := strings.Repeat(hz, 2)
	tail := strings.Repeat(hz, lineLen)
	if step != "" {
		return "\n" + Gray(lead) + BoldAmber(" "+step) + Bold(" "+title+" ") + Gray(tail)
	}
	return "\n" + Gray(lead) + BoldAmber(label) + Gray(tail)
}

// KV formats a column-aligned key-value status line (pads before ANSI wrapping).
func KV(key, val string) string {
	padded := fmt.Sprintf("%-20s", key+":")
	return "  " + Gray(padded) + " " + val
}

// BadgeOK formats an emerald checkmark status string.
func BadgeOK(s string) string {
	if !unicodeEnabled() {
		return Green("[OK] " + s)
	}
	return Green("✔ " + s)
}

// BadgeWarn formats an amber warning status string.
func BadgeWarn(s string) string {
	if !unicodeEnabled() {
		return Orange("[WARN] " + s)
	}
	return Orange("! " + s)
}

// BadgeErr formats a coral red error status string.
func BadgeErr(s string) string {
	if !unicodeEnabled() {
		return Red("[ERR] " + s)
	}
	return Red("✖ " + s)
}

// StripBracketPaste removes terminal bracketed-paste escape sequences.
func StripBracketPaste(s string) string {
	s = strings.ReplaceAll(s, "\x1b[200~", "")
	s = strings.ReplaceAll(s, "\x1b[201~", "")
	return strings.TrimSpace(s)
}
