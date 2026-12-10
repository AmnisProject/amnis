// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	configFlagName      = "config"
	defaultRunDir       = "runs"
	defaultOptPrefix    = "/opt"
	testbenchName       = "amnis-testbench"
	stageFailureErr     = "testbench: one or more stages failed"
	configRequiredErr   = "testbench: --config is required"
	targetFieldsErr     = "testbench: target host, user and key are required"
	scenarioRequiredErr = "testbench: at least one scenario is required"
	sopsDecryptTimeout  = 15 * time.Second
)

var sopsDecryptFile = defaultSOPSDecrypt

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet(testbenchName, flag.ContinueOnError)
	configPath := fs.String(configFlagName, "", "Path to testbench YAML config (supports plain YAML or *.sops.yaml)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*configPath) == "" {
		return errors.New(configRequiredErr)
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	if err := validateConfig(cfg); err != nil {
		return err
	}
	if !cfg.Target.SingleTarget {
		return errors.New("testbench: single-target mode is required")
	}
	runner := Runner{cfg: cfg}
	results := runner.Run(context.Background())
	if err := (Reporter{}).Write(results, cfg.Output.BundleDir); err != nil {
		return err
	}
	if !allOK(results) {
		return errors.New(stageFailureErr)
	}
	return nil
}

func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("testbench: read config: %w", err)
	}
	if isSOPSEncrypted(path, data) {
		data, err = sopsDecryptFile(path)
		if err != nil {
			return nil, fmt.Errorf("testbench: sops decrypt config: %w", err)
		}
	}
	expanded := os.ExpandEnv(string(data))
	var cfg Config
	if err := yaml.Unmarshal([]byte(expanded), &cfg); err != nil {
		return nil, fmt.Errorf("testbench: parse config: %w", err)
	}
	if cfg.Target.EntwarePrefix == "" {
		cfg.Target.EntwarePrefix = defaultOptPrefix
	}
	if cfg.Output.BundleDir == "" {
		cfg.Output.BundleDir = defaultRunDir
	}
	cfg.Target.SingleTarget = true
	return &cfg, nil
}

func isSOPSEncrypted(path string, data []byte) bool {
	if strings.Contains(path, ".sops.") && bytes.Contains(data, []byte("ENC[AES256_GCM,")) {
		return true
	}
	return bytes.Contains(data, []byte("\nsops:")) && bytes.Contains(data, []byte("ENC[AES256_GCM,"))
}

func defaultSOPSDecrypt(path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sopsDecryptTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sops", "--decrypt", path)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return out, nil
}

func validateConfig(cfg *Config) error {
	if cfg.Target.Host == "" || cfg.Target.User == "" || cfg.Target.Key == "" {
		return errors.New(targetFieldsErr)
	}
	cfg.Target.SingleTarget = true
	if len(cfg.Scenarios) == 0 {
		return errors.New(scenarioRequiredErr)
	}
	if cfg.Output.BundleDir == "" {
		cfg.Output.BundleDir = defaultRunDir
	}
	return nil
}

func allOK(results []Result) bool {
	for _, result := range results {
		if !result.OK {
			return false
		}
	}
	return true
}
