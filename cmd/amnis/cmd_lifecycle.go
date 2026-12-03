package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

const (
	pathPIDFile    = "/var/run/amnis.pid"
	modeStandalone = config.DefaultDNSMode
)

func resolvePIDFile() string {
	if env := os.Getenv("AMNIS_PID_FILE"); env != "" {
		return env
	}
	return pathPIDFile
}

func isProcessAlive(pidFile string) bool {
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

func runStatus(cfg *config.AmnisConfig) {
	tui.RenderStatus(os.Stdout, cfg, tui.StatusOptions{
		PIDFile:  resolvePIDFile(),
		IsPaused: isServicePaused(),
	})
}

func runStatusCmd(ctx context.Context, cfg *config.AmnisConfig, args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	var watch, asJSON bool
	fs.BoolVar(&watch, "watch", false, "Live refresh every 2 seconds")
	fs.BoolVar(&watch, "w", false, "Alias for --watch")
	fs.BoolVar(&asJSON, "json", false, "Output structured JSON snapshot")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if asJSON {
		snap := tui.BuildStatusSnapshot(cfg, tui.StatusOptions{
			PIDFile:  resolvePIDFile(),
			IsPaused: isServicePaused(),
		})
		return writeJSON(os.Stdout, snap)
	}
	if !watch {
		runStatus(cfg)
		return nil
	}

	watchCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		var buf bytes.Buffer
		tui.RenderStatus(&buf, cfg, tui.StatusOptions{
			PIDFile:  resolvePIDFile(),
			IsPaused: isServicePaused(),
		})
		_, _ = fmt.Fprintln(&buf, tui.Gray("  Press Ctrl+C to exit live watch mode (refreshing every 2s)..."))
		_, _ = fmt.Fprint(os.Stdout, tui.ClearScreen(), buf.String())
		select {
		case <-watchCtx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func renderServiceLogs(args []string) error {
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	var queries, resources bool
	var linesLimit int
	var level string
	fs.BoolVar(&queries, "queries", false, "Show DNS snooping query log (/opt/var/log/amnis-queries.log)")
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
	fmt.Println(strings.Join(filtered, "\n"))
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

func restartIfDaemonRunning() {
	if isProcessAlive(resolvePIDFile()) {
		_ = execServiceCommand("restart")
	}
}
