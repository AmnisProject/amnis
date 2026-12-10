// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import "github.com/AmnisProject/amnis/internal/platform/termui"

// RenderQR encodes text as a compact UTF-8 half-block QR code.
func RenderQR(text string) (string, error) {
	return termui.RenderQR(text)
}
