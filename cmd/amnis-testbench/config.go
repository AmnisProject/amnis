// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"strings"
)

// Config holds the full orchestrator contract for a single testbench run.
type Config struct {
	Target struct {
		Host          string `yaml:"host"`
		Port          int    `yaml:"port"`
		User          string `yaml:"user"`
		Key           string `yaml:"key"`
		Arch          string `yaml:"arch"`
		EntwarePrefix string `yaml:"entware_prefix"`
		SingleTarget  bool   `yaml:"single_target"`
	} `yaml:"target"`
	Artefacts struct {
		LocalBinary  string `yaml:"local_binary"`
		BinaryURL    string `yaml:"binary_url"`
		ChecksumURL  string `yaml:"checksum_url"`
		SignatureURL string `yaml:"signature_url"`
		Preset       string `yaml:"preset"`
	} `yaml:"artefacts"`
	Scenarios []string `yaml:"scenarios"`
	Budget    struct {
		TotalDuration  string `yaml:"total_duration"`
		StressDuration string `yaml:"stress_duration"`
	} `yaml:"budget"`
	Output struct {
		BundleDir string `yaml:"bundle_dir"`
	} `yaml:"output"`

	sshExec    func(ctx context.Context, cfg *Config, remoteCmd string) (string, error)
	scpFile    func(ctx context.Context, cfg *Config, localPath, remotePath string) error
	scpGetFile func(ctx context.Context, cfg *Config, remotePath, localPath string) error
}

func (c *Config) prefix() string {
	if c == nil || strings.TrimSpace(c.Target.EntwarePrefix) == "" {
		return defaultOptPrefix
	}
	return strings.TrimRight(c.Target.EntwarePrefix, "/")
}
