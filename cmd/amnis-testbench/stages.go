// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Result describes a single orchestrator stage outcome.
type Result struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

// Stage runs one step of the testbench pipeline.
type Stage interface {
	Name() string
	Run(context.Context, *Config) Result
}

const msgNilConfig = "nil config"

// shellQuote wraps s in POSIX single quotes so untrusted values cannot inject shell commands.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func sshExec(ctx context.Context, cfg *Config, remoteCmd string) (string, error) {
	if cfg != nil && cfg.sshExec != nil {
		return cfg.sshExec(ctx, cfg, remoteCmd)
	}
	return defaultSSHExec(ctx, cfg, remoteCmd)
}

func scpFile(ctx context.Context, cfg *Config, localPath, remotePath string) error {
	if cfg != nil && cfg.scpFile != nil {
		return cfg.scpFile(ctx, cfg, localPath, remotePath)
	}
	return defaultSCPFile(ctx, cfg, localPath, remotePath)
}

func scpGetFile(ctx context.Context, cfg *Config, remotePath, localPath string) error {
	if cfg != nil && cfg.scpGetFile != nil {
		return cfg.scpGetFile(ctx, cfg, remotePath, localPath)
	}
	return defaultSCPGetFile(ctx, cfg, remotePath, localPath)
}

func expandKeyPath(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func sshPort(cfg *Config) string {
	if cfg.Target.Port > 0 {
		return strconv.Itoa(cfg.Target.Port)
	}
	return "222"
}

func sshBaseArgs(cfg *Config) []string {
	return []string{
		"-p", sshPort(cfg),
		"-i", expandKeyPath(cfg.Target.Key),
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "ConnectTimeout=10",
		fmt.Sprintf("%s@%s", cfg.Target.User, cfg.Target.Host),
	}
}

func defaultSSHExec(ctx context.Context, cfg *Config, remoteCmd string) (string, error) {
	args := append(sshBaseArgs(cfg), remoteCmd)
	out, err := exec.CommandContext(ctx, "ssh", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func defaultSCPFile(ctx context.Context, cfg *Config, localPath, remotePath string) error {
	data, err := os.ReadFile(localPath)
	if err != nil {
		return err
	}
	args := append(sshBaseArgs(cfg), "cat > "+shellQuote(remotePath))
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdin = bytes.NewReader(data)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("scp %s -> %s: %s (%w)", localPath, remotePath, strings.TrimSpace(string(out)), err)
	}
	return nil
}

func defaultSCPGetFile(ctx context.Context, cfg *Config, remotePath, localPath string) error {
	args := append(sshBaseArgs(cfg), "cat "+shellQuote(remotePath))
	out, err := exec.CommandContext(ctx, "ssh", args...).Output()
	if err != nil {
		return fmt.Errorf("scp get %s: %w", remotePath, err)
	}
	if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(localPath, out, 0o600)
}
