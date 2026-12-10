// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package termui

import (
	"os"
	"strings"

	"rsc.io/qr"
)

const (
	qrQuietZone = 2
	qrBlackOnW  = "\033[30;47m"
	qrReset     = "\033[0m"
)

func qrColorsEnabled() bool {
	return os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
}

// RenderQR encodes text as a compact UTF-8 half-block QR code with high-contrast
// black-on-white ANSI styling and a 2-module quiet zone for reliable mobile scanning.
func RenderQR(text string) (string, error) {
	code, err := qr.Encode(strings.TrimSpace(text), qr.L)
	if err != nil {
		return "", err
	}

	size := code.Size
	total := size + qrQuietZone*2
	isBlack := func(x, y int) bool {
		qx := x - qrQuietZone
		qy := y - qrQuietZone
		if qx < 0 || qy < 0 || qx >= size || qy >= size {
			return false
		}
		return code.Black(qx, qy)
	}

	useColor := qrColorsEnabled()
	var b strings.Builder
	for y := 0; y < total; y += 2 {
		b.WriteString("  ")
		if useColor {
			b.WriteString(qrBlackOnW)
		}
		for x := 0; x < total; x++ {
			top := isBlack(x, y)
			bot := y+1 < total && isBlack(x, y+1)
			switch {
			case top && bot:
				b.WriteRune('█')
			case top && !bot:
				b.WriteRune('▀')
			case !top && bot:
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
		if useColor {
			b.WriteString(qrReset)
		}
		b.WriteByte('\n')
	}
	return b.String(), nil
}
