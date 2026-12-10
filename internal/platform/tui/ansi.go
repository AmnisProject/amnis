// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"io"

	"github.com/AmnisProject/amnis/internal/platform/termui"
)

func writeln(w io.Writer, a ...any)               { termui.Writeln(w, a...) }
func writef(w io.Writer, format string, a ...any) { termui.Writef(w, format, a...) }

// Amber styles text in the Amnezia Amber brand accent.
func Amber(s string) string { return termui.Amber(s) }

// BoldAmber styles text in bold Amnezia Amber.
func BoldAmber(s string) string { return termui.BoldAmber(s) }

// Cyan styles text in the Amnis River Teal accent.
func Cyan(s string) string { return termui.Cyan(s) }

// BoldCyan styles text in bold River Teal.
func BoldCyan(s string) string { return termui.BoldCyan(s) }

// Green styles text in emerald OK green.
func Green(s string) string { return termui.Green(s) }

// BoldGreen styles text in bold emerald green.
func BoldGreen(s string) string { return termui.BoldGreen(s) }

// Orange styles text in amber warning color.
func Orange(s string) string { return termui.Orange(s) }

// Red styles text in coral red.
func Red(s string) string { return termui.Red(s) }

// Gray styles text in muted neutral gray.
func Gray(s string) string { return termui.Gray(s) }

// Bold styles text in terminal-native bold.
func Bold(s string) string { return termui.Bold(s) }

// ClearScreen returns the ANSI clear sequence when interactive colors are enabled.
func ClearScreen() string { return termui.ClearScreen() }

// Truncate clamps s to maxRunes visual characters with an ellipsis when needed.
func Truncate(s string, maxRunes int) string { return termui.Truncate(s, maxRunes) }

// PadRight pads plain text s on the right to width runes BEFORE ANSI wrapping.
func PadRight(s string, width int) string { return termui.PadRight(s, width) }

// Banner renders a top-level rounded header box clamped to 78 columns.
func Banner(title, subtitle string) string { return termui.Banner(title, subtitle) }

// Section renders a horizontal section divider with a title.
func Section(step, title string) string { return termui.Section(step, title) }

// KV formats a column-aligned key-value status line (pads before ANSI wrapping).
func KV(key, val string) string { return termui.KV(key, val) }

// BadgeOK formats an emerald checkmark status string.
func BadgeOK(s string) string { return termui.BadgeOK(s) }

// BadgeWarn formats an amber warning status string.
func BadgeWarn(s string) string { return termui.BadgeWarn(s) }

// BadgeErr formats a coral red error status string.
func BadgeErr(s string) string { return termui.BadgeErr(s) }

// StripBracketPaste removes terminal bracketed-paste escape sequences.
func StripBracketPaste(s string) string { return termui.StripBracketPaste(s) }
