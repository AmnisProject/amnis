// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"io"

	"github.com/AmnisProject/amnis/internal/platform/termui"
)

// IsStdinTTY reports whether os.Stdin is attached to a real terminal device.
func IsStdinTTY() bool { return termui.IsStdinTTY() }

// ReadPassword reads a secret line from os.Stdin with terminal echo disabled when stdin is a TTY.
func ReadPassword(w io.Writer, prompt string) (string, error) {
	return termui.ReadPassword(w, prompt)
}
