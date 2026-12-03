package main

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
	"github.com/AmnisProject/amnis/internal/platform/tui"
	"github.com/AmnisProject/amnis/internal/platform/updater"
)

var (
	targetAmnisBin  = platform.DefaultPaths().AmnisBin
	targetAmnisLink = platform.DefaultPaths().AmnisLink
	targetAWGBin    = platform.DefaultPaths().AWGBin
	githubAPIBase   = "https://api.github.com"
	otaHTTPClient   = &http.Client{Timeout: 60 * time.Second}
	verifyNewBinary = updater.DefaultVerifyNewBinary
	waitDaemonReady = updater.DefaultWaitDaemonReady
)

func runUpdate(ctx context.Context, args []string, l *logger.Logger) error {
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

	out := os.Stdout
	_, _ = fmt.Fprintln(out, tui.Banner("AMNIS OTA UPDATER", "In-Place Binary & Userspace AWG 3.1+ Upgrade"))

	svc := updater.NewService(&updater.Config{
		CurrentVersion:  version,
		RepoURL:         repoURL,
		GitHubAPIBase:   githubAPIBase,
		TargetAmnisBin:  targetAmnisBin,
		TargetAmnisLink: targetAmnisLink,
		TargetAWGBin:    targetAWGBin,
		HTTPClient:      otaHTTPClient,
		VerifyNewBinary: verifyNewBinary,
		RestartService: func(_ context.Context) error {
			return execServiceCommand("restart")
		},
		Log: l,
	})

	explicitVer := strings.TrimSpace(targetVer)
	if explicitVer == "" {
		_, _ = fmt.Fprintf(out, "  • Checking latest release on %s...\n", tui.Gray(repoURL))
		chk := svc.Check(ctx, true)
		if chk.Error != "" {
			return fmt.Errorf("update: failed to query latest release: %s", chk.Error)
		}
		targetVer = chk.Latest
	}
	if !strings.HasPrefix(targetVer, "v") {
		targetVer = "v" + targetVer
	}
	if explicitVer == "" && !force && updater.IsSameReleaseVersion(version, targetVer) {
		_, _ = fmt.Fprintf(out, "\n  %s\n\n", tui.BadgeOK("Already running latest release "+targetVer+" (use --force to reinstall)"))
		return nil
	}
	if checkOnly {
		_, _ = fmt.Fprintf(out, "\n  %s %s -> %s\n\n", tui.BadgeWarn("Update available:"), tui.Gray(version), tui.BoldAmber(targetVer))
		return nil
	}
	archTarget, _, err := updater.ResolveArch(runtime.GOARCH)
	if err != nil {
		return err
	}

	_, _ = fmt.Fprintf(out, "  • Target Release: %s -> %s (%s)\n", tui.Gray(version), tui.BoldAmber(targetVer), tui.Bold(archTarget))
	_, _ = fmt.Fprintf(out, "  • Downloading & verifying SHA-256...\n")

	stage, err := svc.StageAndVerify(ctx, targetVer, repoURL)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "  • Integrity:      %s\n", tui.BadgeOK("SHA-256 verified"))
	_, _ = fmt.Fprintf(out, "  • Installed:      %s\n", tui.Bold(targetAmnisBin))
	if stage.InstalledAWG {
		_, _ = fmt.Fprintf(out, "  • Bundled AWG:    %s\n", tui.Bold(targetAWGBin))
	}

	l.Info("OTA binary update completed", "op", "update")
	_, _ = fmt.Fprintf(out, "  • Restarting service (%s)...\n", tui.Cyan(serviceScriptPath))
	if restartErr := svc.RestartWithRollback(ctx, stage.Backup); restartErr != nil {
		return restartErr
	}
	if waitDaemonReady(ctx, 5*time.Second) {
		_, _ = fmt.Fprintf(out, "  • Service ready:  %s\n", tui.BadgeOK("DNS proxy listening"))
	} else {
		_, _ = fmt.Fprintf(out, "  • Service ready:  %s\n", tui.BadgeWarn("DNS proxy did not respond within 5s (verify with 'amnis doctor')"))
	}
	_, _ = fmt.Fprintf(out, "\n  %s\n\n", tui.BadgeOK("Amnis successfully updated to "+stage.TargetVersion))
	return nil
}

func deriveReleaseAPIURL(repoURL string) (apiURL string, isGitHub bool, err error) {
	return updater.DeriveReleaseAPIURL(repoURL, githubAPIBase)
}

func resolveUpdateArch(goarch string) (target, sumSuffix string, err error) {
	return updater.ResolveArch(goarch)
}

func fetchLatestReleaseTag(ctx context.Context, apiURL string, isGitHub bool) (string, error) {
	return updater.FetchLatestReleaseTag(ctx, otaHTTPClient, apiURL, isGitHub)
}

func verifyFileSHA256(filePath, fileName, sumPath string) error {
	return updater.VerifyFileSHA256(filePath, fileName, sumPath)
}
