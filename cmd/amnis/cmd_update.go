// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"net/http"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/updater"
)

var (
	targetAmnisBin  = platform.DefaultPaths().AmnisBin
	targetAmnisLink = platform.DefaultPaths().AmnisLink
	targetAWGBin    = platform.DefaultPaths().AWGBin
	githubAPIBase   = "https://api.github.com"
	otaHTTPClient   *http.Client // nil uses updater's hardened default client; overridable in tests
	verifyNewBinary = updater.DefaultVerifyNewBinary
	waitDaemonReady = updater.DefaultWaitDaemonReady
)

func runUpdate(ctx context.Context, args []string, l *logger.Logger) error {
	return cli.RunUpdate(ctx, args, l, &cli.UpdateOptions{
		CurrentVersion:  version,
		ServiceScript:   serviceScriptPath,
		GitHubAPIBase:   githubAPIBase,
		TargetAmnisBin:  targetAmnisBin,
		TargetAmnisLink: targetAmnisLink,
		TargetAWGBin:    targetAWGBin,
		HTTPClient:      otaHTTPClient,
		VerifyNewBinary: verifyNewBinary,
		WaitDaemonReady: waitDaemonReady,
		RestartService: func(_ context.Context) error {
			return execServiceCommand("restart")
		},
	})
}

func deriveReleaseAPIURL(repoURL string) (apiURL string, isGitHub bool, err error) {
	return updater.DeriveReleaseAPIURL(repoURL, githubAPIBase)
}

func resolveUpdateArch(goarch string) (target, sumSuffix string, err error) {
	return updater.ResolveArch(goarch)
}

func fetchLatestReleaseTag(ctx context.Context, apiURL string, isGitHub bool) (string, error) {
	cli := otaHTTPClient
	if cli == nil {
		cli = updater.DefaultHTTPClient()
	}
	return updater.FetchLatestReleaseTag(ctx, cli, apiURL, isGitHub)
}

func verifyFileSHA256(filePath, fileName, sumPath string) error {
	return updater.VerifyFileSHA256(filePath, fileName, sumPath)
}
