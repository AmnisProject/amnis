package tui

import "github.com/AmnisProject/amnis/internal/platform/termui"

// RenderQR encodes text as a compact UTF-8 half-block QR code.
func RenderQR(text string) (string, error) {
	return termui.RenderQR(text)
}
