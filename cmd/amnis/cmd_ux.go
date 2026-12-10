// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"io"

	"github.com/AmnisProject/amnis/internal/cli"
)

func isHelpFlag(arg string) bool                    { return cli.IsHelpFlag(arg) }
func writeJSON(w io.Writer, v any) error            { return cli.WriteJSON(w, v) }
func hasFlag(args []string, targets ...string) bool { return cli.HasFlag(args, targets...) }
func renderLines(lines ...string)                   { cli.RenderLines(lines...) }

func confirmDestructive(prompt string, autoYes bool) (bool, error) {
	return cli.ConfirmDestructive(prompt, autoYes)
}
