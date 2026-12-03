package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/platform/tui"
)

func isHelpFlag(arg string) bool {
	return arg == "-h" || arg == "--help" || arg == "help"
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func hasFlag(args []string, targets ...string) bool {
	for _, a := range args {
		for _, t := range targets {
			if a == t {
				return true
			}
		}
	}
	return false
}

func renderLines(lines ...string) {
	for _, line := range lines {
		_, _ = fmt.Fprintln(os.Stdout, line)
	}
}

func renderPrompt(prompt string) {
	_, _ = fmt.Fprint(os.Stdout, prompt)
}

func confirmDestructive(prompt string, autoYes bool) (bool, error) {
	if autoYes {
		return true, nil
	}
	if !tui.IsStdinTTY() {
		return false, errors.New("confirmation required in non-interactive mode (pass --yes to proceed)")
	}
	renderPrompt("  " + tui.Orange(prompt) + " [y/N]: ")
	sc := bufio.NewScanner(os.Stdin)
	if !sc.Scan() {
		return false, nil
	}
	switch strings.ToLower(strings.TrimSpace(sc.Text())) {
	case "y", "yes", "д", "да":
		return true, nil
	default:
		return false, nil
	}
}
