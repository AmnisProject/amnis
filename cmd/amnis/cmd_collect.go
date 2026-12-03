package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

func runCollect(ctx context.Context, l *logger.Logger, args ...string) error {
	fs := flag.NewFlagSet("collect", flag.ContinueOnError)
	outputFile := platform.DefaultPaths().DiagArchiveFile
	fs.StringVar(&outputFile, "output", outputFile, "Diagnostic archive output path")
	fs.StringVar(&outputFile, "o", outputFile, "Alias for --output")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	l.Info("starting diagnostic collection",
		slog.String(logger.KeyOp, logger.OpCollect),
		slog.String(logger.KeyCollectArchive, outputFile))

	if err := os.MkdirAll(filepath.Dir(outputFile), 0o755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	f, err := os.Create(outputFile)
	if err != nil {
		return fmt.Errorf("failed to create archive: %w", err)
	}

	if err := diag.WriteSanitizedArchive(ctx, f, l); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("collect: close archive: %w", err)
	}

	sizeKB := ""
	if st, stErr := os.Stat(outputFile); stErr == nil {
		sizeKB = fmt.Sprintf(" (%.1f KB)", float64(st.Size())/1024.0)
	}
	renderLines(
		"  "+tui.BadgeOK("Sanitized diagnostic bundle saved: "+tui.Bold(outputFile)+tui.Gray(sizeKB)),
		"  "+tui.Gray("Private keys, preshared keys, and WebUI password hashes were automatically stripped."),
	)

	l.Info("diagnostic collection finished successfully",
		slog.String(logger.KeyOp, logger.OpCollect),
		slog.String(logger.KeyCollectArchive, outputFile))
	return nil
}
