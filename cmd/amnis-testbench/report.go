// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ReportPayload is written as result.json in Output.BundleDir.
type ReportPayload struct {
	Timestamp time.Time `json:"timestamp"`
	Verdict   string    `json:"verdict"`
	Status    string    `json:"status"`
	Stages    []Result  `json:"stages"`
}

// Reporter writes testbench results to disk.
type Reporter struct{}

// Write persists verdict and per-stage outcomes to outDir/result.json.
func (Reporter) Write(results []Result, outDir string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("testbench: create report dir: %w", err)
	}
	resultPath := filepath.Join(outDir, "result.json")
	verdict := "green"
	if !allOK(results) {
		verdict = "red"
	}
	payload := ReportPayload{
		Timestamp: time.Now().UTC(),
		Verdict:   verdict,
		Status:    verdict,
		Stages:    results,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("testbench: marshal report: %w", err)
	}
	if err := os.WriteFile(resultPath, data, 0o600); err != nil {
		return fmt.Errorf("testbench: write report: %w", err)
	}
	return nil
}
