// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package cli provides vendor-neutral CLI command handlers and daemon wiring helpers
// shared between cmd/amnis (Keenetic) and cmd/amnis-wrt (OpenWrt) with zero platform coupling.
package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/termui"
)

// HasFlag reports whether any of names appears in args.
func HasFlag(args []string, names ...string) bool {
	for _, a := range args {
		for _, n := range names {
			if a == n {
				return true
			}
		}
	}
	return false
}

// IsHelpFlag reports whether arg requests command help.
func IsHelpFlag(arg string) bool {
	return arg == "-h" || arg == "--help" || arg == "help"
}

// WriteJSON encodes v as indented JSON to w.
func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// RenderLines writes each line to stdout.
func RenderLines(lines ...string) {
	for _, line := range lines {
		termui.Writeln(os.Stdout, line)
	}
}

// ResolvePIDFile returns AMNIS_PID_FILE if set, or the active platform's default PID path.
func ResolvePIDFile() string {
	if env := os.Getenv("AMNIS_PID_FILE"); env != "" {
		return env
	}
	return platform.DefaultPaths().PIDFile
}

// IsProcessAlive checks whether the PID stored in pidFile is currently alive.
func IsProcessAlive(pidFile string) bool {
	data, err := os.ReadFile(pidFile)
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}

// RenderServiceLogs displays filtered trailing lines from the system or DNS query log.
func RenderServiceLogs(args []string) error {
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	var queries, resources bool
	var linesLimit int
	var level string
	fs.BoolVar(&queries, "queries", false, "Show DNS snooping query log")
	fs.BoolVar(&queries, "q", false, "Alias for --queries")
	fs.BoolVar(&resources, "resources", false, "Filter for resource-heartbeat entries")
	fs.BoolVar(&resources, "r", false, "Alias for --resources")
	fs.IntVar(&linesLimit, "n", 50, "Number of trailing log lines to print")
	fs.StringVar(&level, "level", "all", "Minimum log level filter (all|warn|error)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	paths := platform.DefaultPaths()
	logFile := paths.LogFile
	if queries {
		logFile = paths.QueryLogFile
	}
	lines, err := readLogTail(logFile, 128*1024)
	if err != nil {
		return fmt.Errorf("logs: cannot read %s: %w", logFile, err)
	}
	lvl := strings.ToLower(strings.TrimSpace(level))
	var filtered []string
	for _, line := range lines {
		if resources && !strings.Contains(line, "resource-heartbeat") {
			continue
		}
		if lvl == "error" && !strings.Contains(line, "level=ERROR") {
			continue
		}
		if lvl == "warn" && !strings.Contains(line, "level=WARN") && !strings.Contains(line, "level=ERROR") {
			continue
		}
		filtered = append(filtered, line)
	}
	if linesLimit > 0 && len(filtered) > linesLimit {
		filtered = filtered[len(filtered)-linesLimit:]
	}
	termui.Writeln(os.Stdout, strings.Join(filtered, "\n"))
	return nil
}

func readLogTail(path string, maxBytes int64) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	if info, statErr := f.Stat(); statErr == nil && info.Size() > maxBytes {
		_, _ = f.Seek(-maxBytes, io.SeekEnd)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimRight(string(data), "\n")
	if trimmed == "" {
		return nil, nil
	}
	return strings.Split(trimmed, "\n"), nil
}

// ConfirmDestructive prompts for interactive confirmation unless autoYes is true.
func ConfirmDestructive(prompt string, autoYes bool) (bool, error) {
	if autoYes {
		return true, nil
	}
	if !termui.IsStdinTTY() {
		return false, errors.New("confirmation required in non-interactive mode (pass --yes to proceed)")
	}
	termui.Writef(os.Stdout, "  %s [y/N]: ", termui.Orange(prompt))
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

func callReload(fn func()) {
	if fn != nil {
		fn()
	}
}
