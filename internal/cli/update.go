// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/termui"
	"github.com/AmnisProject/amnis/internal/platform/updater"
)

// UpdateOptions configures the shared fail-closed SHA-256 OTA updater CLI command.
type UpdateOptions struct {
	CurrentVersion  string
	ServiceScript   string
	GitHubAPIBase   string
	ArchivePrefix   string
	ChecksumName    string
	TargetAmnisBin  string
	TargetAmnisLink string
	TargetAWGBin    string
	HTTPClient      *http.Client
	VerifyNewBinary func(ctx context.Context, binPath string) error
	WaitDaemonReady func(ctx context.Context, timeout time.Duration) bool
	RestartService  func(ctx context.Context) error
}

// RunUpdate performs a fail-closed SHA-256 OTA upgrade with transactional .bak rollback.
func RunUpdate(ctx context.Context, args []string, l *logger.Logger, opts *UpdateOptions) error {
	var eff UpdateOptions
	if opts != nil {
		eff = *opts
	}
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	var targetVer, repoURL string
	var force, checkOnly bool
	fs.StringVar(&targetVer, "version", "", "Target release tag (default: latest release)")
	fs.StringVar(&repoURL, "repo", updater.DefaultReleaseRepo, "Release repository base URL")
	fs.BoolVar(&force, "force", false, "Reinstall even if already running the target release")
	fs.BoolVar(&checkOnly, "check", false, "Check for available update without installing")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	paths := platform.DefaultPaths()
	if eff.TargetAmnisBin == "" {
		eff.TargetAmnisBin = paths.AmnisBin
	}
	if eff.TargetAmnisLink == "" {
		eff.TargetAmnisLink = paths.AmnisLink
	}
	if eff.TargetAWGBin == "" {
		eff.TargetAWGBin = paths.AWGBin
	}
	if eff.ServiceScript == "" {
		eff.ServiceScript = paths.InitScript
	}
	if eff.WaitDaemonReady == nil {
		eff.WaitDaemonReady = updater.DefaultWaitDaemonReady
	}

	out := os.Stdout
	termui.Writeln(out, termui.Banner("AMNIS OTA UPDATER", "In-Place Binary & Userspace AWG 3.1+ Upgrade"))

	svc := updater.NewService(&updater.Config{
		CurrentVersion:  eff.CurrentVersion,
		RepoURL:         repoURL,
		GitHubAPIBase:   eff.GitHubAPIBase,
		ArchivePrefix:   eff.ArchivePrefix,
		ChecksumName:    eff.ChecksumName,
		TargetAmnisBin:  eff.TargetAmnisBin,
		TargetAmnisLink: eff.TargetAmnisLink,
		TargetAWGBin:    eff.TargetAWGBin,
		HTTPClient:      eff.HTTPClient,
		VerifyNewBinary: eff.VerifyNewBinary,
		RestartService:  eff.RestartService,
		Log:             l,
	})

	explicitVer := strings.TrimSpace(targetVer)
	if explicitVer == "" {
		termui.Writef(out, "  • Checking latest release on %s...\n", termui.Gray(repoURL))
		chk := svc.Check(ctx, true)
		if chk.Error != "" {
			return fmt.Errorf("update: failed to query latest release: %s", chk.Error)
		}
		targetVer = chk.Latest
	}
	if !strings.HasPrefix(targetVer, "v") {
		targetVer = "v" + targetVer
	}
	if explicitVer == "" && !force && updater.IsSameReleaseVersion(eff.CurrentVersion, targetVer) {
		termui.Writef(out, "\n  %s\n\n", termui.BadgeOK("Already running latest release "+targetVer+" (use --force to reinstall)"))
		return nil
	}
	if checkOnly {
		termui.Writef(out, "\n  %s %s -> %s\n\n", termui.BadgeWarn("Update available:"), termui.Gray(eff.CurrentVersion), termui.BoldAmber(targetVer))
		return nil
	}
	archTarget, _, err := updater.ResolveArch(runtime.GOARCH)
	if err != nil {
		return err
	}

	termui.Writef(out, "  • Target Release: %s -> %s (%s)\n", termui.Gray(eff.CurrentVersion), termui.BoldAmber(targetVer), termui.Bold(archTarget))
	termui.Writef(out, "  • Downloading & verifying SHA-256...\n")

	stage, err := svc.StageAndVerify(ctx, targetVer, repoURL)
	if err != nil {
		return err
	}
	termui.Writef(out, "  • Integrity:      %s\n", termui.BadgeOK("SHA-256 verified"))
	termui.Writef(out, "  • Installed:      %s\n", termui.Bold(eff.TargetAmnisBin))
	if stage.InstalledAWG {
		termui.Writef(out, "  • Bundled AWG:    %s\n", termui.Bold(eff.TargetAWGBin))
	}

	l.Info("OTA binary update completed", "op", "update")
	termui.Writef(out, "  • Restarting service (%s)...\n", termui.Cyan(eff.ServiceScript))
	_ = os.Remove(paths.ReadyFile)
	if restartErr := svc.RestartWithRollback(ctx, stage.Backup); restartErr != nil {
		return restartErr
	}
	if eff.WaitDaemonReady(ctx, 12*time.Second) {
		termui.Writef(out, "  • Service ready:  %s\n", termui.BadgeOK("daemon & data plane operational"))
	} else {
		termui.Writef(out, "  • Service ready:  %s\n", termui.BadgeWarn("daemon did not become ready within 12s (verify with 'amnis doctor')"))
	}
	termui.Writef(out, "\n  %s\n\n", termui.BadgeOK("Amnis successfully updated to "+stage.TargetVersion))
	return nil
}
